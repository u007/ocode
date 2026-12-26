package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/u007/ocode/internal/hook"
	"github.com/u007/ocode/internal/ocr"
	"github.com/u007/ocode/internal/snapshot"
	"github.com/u007/ocode/internal/sysperm"
	"github.com/u007/ocode/internal/wallpaper"
)

const (
	lastModelKey          = "last_model"
	lastThinkingBudgetKey = "last_thinking_budget"
)

var profileNameRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// ProfileDelta is a sparse overlay for OcodeConfig and Config-level fields.
// Only present fields override the base; absent fields inherit.
type ProfileDelta struct {
	DisplayName             *string                `json:"display_name,omitempty"`
	Model                   *string                `json:"model,omitempty"`
	Provider                map[string]interface{} `json:"provider,omitempty"`
	MCP                     map[string]MCPConfig   `json:"mcp,omitempty"`
	Permission              map[string]interface{} `json:"permission,omitempty"`
	SmallModel              *string                `json:"small_model,omitempty"`
	SmallModelEnabled       *bool                  `json:"small_model_enabled,omitempty"`
	RecapModel              *string                `json:"recap_model,omitempty"`
	RecapModelEnabled       *bool                  `json:"recap_model_enabled,omitempty"`
	ExplorerModel           *string                `json:"explorer_model,omitempty"`
	ExplorerModelEnabled    *bool                  `json:"explorer_model_enabled,omitempty"`
	ContextModel            *string                `json:"context_model,omitempty"`
	ContextModelEnabled     *bool                  `json:"context_model_enabled,omitempty"`
	SpeechSummaryModel      *string                `json:"speech_summary_model,omitempty"`
	SpeechSummaryEnabled    *bool                  `json:"speech_summary_enabled,omitempty"`
	Editor                  *string                `json:"editor,omitempty"`
	EditorMode              *string                `json:"editor_mode,omitempty"`
	IDEMode                 *string                `json:"ide_mode,omitempty"`
	MaxSteps                *int                   `json:"max_steps,omitempty"`
	MaxImageDim             *int                   `json:"image_max_dim,omitempty"`
	MemoryEnabled           *bool                  `json:"memory_enabled,omitempty"`
	DocPromptEnabled        *bool                  `json:"doc_prompt_enabled,omitempty"`
	TerminalShell           *string                `json:"terminal_shell,omitempty"`
	TerminalFontFamily      *string                `json:"terminal_font_family,omitempty"`
	TerminalFontSize        *int                   `json:"terminal_font_size,omitempty"`
	TerminalScrollbackLines *int                   `json:"terminal_scrollback_lines,omitempty"`
	TUI                     *TUIConfig             `json:"tui,omitempty"`
	// Identity fields: "" means unset. Applied by internal/profileenv to local
	// processes run inside a project bound to this profile.
	GitName         string                     `json:"git_name,omitempty"`
	GitEmail        string                     `json:"git_email,omitempty"`
	GitSSHKey       string                     `json:"git_ssh_key,omitempty"`
	ClaudeConfigDir string                     `json:"claude_config_dir,omitempty"`
	Extra           map[string]json.RawMessage `json:"-"`
}

// ProfileIdentity is a profile's git and Claude Code identity. An empty field is
// unset. It is also the wire form of PUT/GET /api/profiles/{name}/identity.
type ProfileIdentity struct {
	GitName         string `json:"git_name"`
	GitEmail        string `json:"git_email"`
	GitSSHKey       string `json:"git_ssh_key"`
	ClaudeConfigDir string `json:"claude_config_dir"`
}

// Identity returns the profile's identity fields.
func (d ProfileDelta) Identity() ProfileIdentity {
	return ProfileIdentity{GitName: d.GitName, GitEmail: d.GitEmail, GitSSHKey: d.GitSSHKey, ClaudeConfigDir: d.ClaudeConfigDir}
}

func ValidateProfileName(name string) error {
	if !profileNameRe.MatchString(name) {
		return fmt.Errorf("invalid profile name %q: must match [a-z0-9_-]{1,32}", name)
	}
	return nil
}

func ProfileOverrideCount(delta ProfileDelta) int {
	n := 0
	if delta.DisplayName != nil {
		n++
	}
	if delta.Model != nil {
		n++
	}
	if len(delta.Provider) > 0 {
		n += len(delta.Provider)
	}
	if len(delta.MCP) > 0 {
		n += len(delta.MCP)
	}
	if len(delta.Permission) > 0 {
		n += len(delta.Permission)
	}
	if delta.SmallModel != nil {
		n++
	}
	if delta.SmallModelEnabled != nil {
		n++
	}
	if delta.RecapModel != nil {
		n++
	}
	if delta.RecapModelEnabled != nil {
		n++
	}
	if delta.ExplorerModel != nil {
		n++
	}
	if delta.ExplorerModelEnabled != nil {
		n++
	}
	if delta.ContextModel != nil {
		n++
	}
	if delta.ContextModelEnabled != nil {
		n++
	}
	if delta.SpeechSummaryModel != nil {
		n++
	}
	if delta.SpeechSummaryEnabled != nil {
		n++
	}
	if delta.Editor != nil {
		n++
	}
	if delta.EditorMode != nil {
		n++
	}
	if delta.IDEMode != nil {
		n++
	}
	if delta.MaxSteps != nil {
		n++
	}
	if delta.MaxImageDim != nil {
		n++
	}
	if delta.MemoryEnabled != nil {
		n++
	}
	if delta.DocPromptEnabled != nil {
		n++
	}
	if delta.TerminalShell != nil {
		n++
	}
	if delta.TerminalFontFamily != nil {
		n++
	}
	if delta.TerminalFontSize != nil {
		n++
	}
	if delta.TerminalScrollbackLines != nil {
		n++
	}
	if delta.TUI != nil {
		n++
	}
	for _, v := range []string{delta.GitName, delta.GitEmail, delta.GitSSHKey, delta.ClaudeConfigDir} {
		if v != "" {
			n++
		}
	}
	return n
}

// EffectiveOcodeConfig returns a copy of base merged with the named profile delta.
func EffectiveOcodeConfig(base *OcodeConfig, profile string) *OcodeConfig {
	if base == nil {
		d := defaultOcodeConfig()
		base = &d
	}
	if profile == "" {
		clone := *base
		return &clone
	}
	delta, ok := base.Profiles[profile]
	if !ok {
		clone := *base
		return &clone
	}
	clone := *base
	clone.Profiles = nil
	if delta.SmallModel != nil {
		clone.SmallModel = *delta.SmallModel
	}
	if delta.SmallModelEnabled != nil {
		clone.SmallModelEnabled = *delta.SmallModelEnabled
	}
	if delta.RecapModel != nil {
		clone.RecapModel = *delta.RecapModel
	}
	if delta.RecapModelEnabled != nil {
		clone.RecapModelEnabled = *delta.RecapModelEnabled
	}
	if delta.ExplorerModel != nil {
		clone.ExplorerModel = *delta.ExplorerModel
	}
	if delta.ExplorerModelEnabled != nil {
		clone.ExplorerModelEnabled = *delta.ExplorerModelEnabled
	}
	if delta.ContextModel != nil {
		clone.ContextModel = *delta.ContextModel
	}
	if delta.ContextModelEnabled != nil {
		clone.ContextModelEnabled = *delta.ContextModelEnabled
	}
	if delta.SpeechSummaryModel != nil {
		clone.SpeechSummaryModel = *delta.SpeechSummaryModel
	}
	if delta.SpeechSummaryEnabled != nil {
		clone.SpeechSummaryEnabled = *delta.SpeechSummaryEnabled
	}
	if delta.Editor != nil {
		clone.Editor = *delta.Editor
	}
	if delta.EditorMode != nil {
		clone.EditorMode = *delta.EditorMode
	}
	if delta.IDEMode != nil {
		clone.IDEMode = *delta.IDEMode
	}
	if delta.MaxSteps != nil {
		clone.MaxSteps = *delta.MaxSteps
	}
	if delta.MaxImageDim != nil {
		clone.MaxImageDim = *delta.MaxImageDim
	}
	if delta.MemoryEnabled != nil {
		clone.MemoryEnabled = *delta.MemoryEnabled
	}
	if delta.DocPromptEnabled != nil {
		clone.DocPromptEnabled = *delta.DocPromptEnabled
	}
	if delta.TerminalShell != nil {
		clone.TerminalShell = *delta.TerminalShell
	}
	if delta.TerminalFontFamily != nil {
		clone.TerminalFontFamily = *delta.TerminalFontFamily
	}
	if delta.TerminalFontSize != nil {
		clone.TerminalFontSize = *delta.TerminalFontSize
	}
	if delta.TerminalScrollbackLines != nil {
		clone.TerminalScrollbackLines = *delta.TerminalScrollbackLines
	}
	if delta.TUI != nil {
		clone.TUI = *delta.TUI
	}
	return &clone
}

// EffectiveConfig applies profile provider/mcp/model overrides to a Config copy.
func EffectiveConfig(base *Config, profile string, profiles map[string]ProfileDelta) *Config {
	if base == nil {
		return nil
	}
	if profile == "" {
		clone := *base
		return &clone
	}
	delta, ok := profiles[profile]
	if !ok {
		clone := *base
		return &clone
	}
	clone := *base
	if delta.Model != nil {
		clone.Model = *delta.Model
	}
	if len(delta.Provider) > 0 {
		if clone.Provider == nil {
			clone.Provider = make(map[string]interface{}, len(delta.Provider))
		} else {
			clone.Provider = cloneProviderMap(clone.Provider)
		}
		for k, v := range delta.Provider {
			clone.Provider[k] = v
		}
	}
	if len(delta.MCP) > 0 {
		if clone.MCP == nil {
			clone.MCP = make(map[string]MCPConfig, len(delta.MCP))
		} else {
			clone.MCP = cloneMCPMap(clone.MCP)
		}
		for k, v := range delta.MCP {
			clone.MCP[k] = v
		}
	}
	if len(delta.Permission) > 0 {
		if clone.Permission == nil {
			clone.Permission = make(map[string]interface{}, len(delta.Permission))
		} else {
			clone.Permission = cloneProviderMap(clone.Permission)
		}
		for k, v := range delta.Permission {
			clone.Permission[k] = v
		}
	}
	return &clone
}

func cloneProviderMap(m map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func cloneMCPMap(m map[string]MCPConfig) map[string]MCPConfig {
	out := make(map[string]MCPConfig, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

type CompactConfig struct {
	Enabled         bool    `json:"enabled"`
	SummaryProvider string  `json:"summary_provider"`
	SummaryModel    string  `json:"summary_model"`
	TokenThreshold  float64 `json:"token_threshold"`
	// MaxInputTokens caps the auto-compaction trigger in absolute tokens; the
	// effective limit is the smaller of this and TokenThreshold * model window.
	// <= 0 resolves to the 400000 runtime default.
	MaxInputTokens        int `json:"max_input_tokens"`
	KeepRecentTurns       int `json:"keep_recent_turns"`
	KeepRecentTokens      int `json:"keep_recent_tokens"`
	MinMessages           int `json:"min_messages"`
	SummaryTimeoutSeconds int `json:"summary_timeout_seconds"`
	// SummaryFirstTokenTimeoutSeconds is the initial inactivity allowance for
	// a compaction batch before its first streamed token. After the first
	// token, SummaryTimeoutSeconds governs subsequent idle periods. A value
	// <= 0 is resolved to the runtime default of 300 seconds; the persisted
	// value itself is left unchanged.
	SummaryFirstTokenTimeoutSeconds int `json:"summary_first_token_timeout_seconds"`
	SummaryMaxRetries               int `json:"summary_max_retries"`
	MaxSummaryInputTokens           int `json:"max_summary_input_tokens"`
}

// CompactConfigPatch is a PARTIAL update to CompactConfig. Every field is a
// pointer so an absent JSON key is distinguishable from an explicit zero:
// applyTo only writes the keys the caller actually sent.
//
// This exists because three independent UI controls write this block (the
// CoworkSidebar compaction on/off toggle, the model picker's direct persist, and
// the Settings → Compact form) and the endpoint used to REPLACE the whole
// struct. A single-field write therefore reset every field it did not mention —
// and a full body the client had fetched before another control changed lost
// that control's edit as well. With merge semantics the client sends only what
// it changed and the server reads the rest fresh from disk.
type CompactConfigPatch struct {
	Enabled                         *bool    `json:"enabled"`
	SummaryProvider                 *string  `json:"summary_provider"`
	SummaryModel                    *string  `json:"summary_model"`
	TokenThreshold                  *float64 `json:"token_threshold"`
	MaxInputTokens                  *int     `json:"max_input_tokens"`
	KeepRecentTurns                 *int     `json:"keep_recent_turns"`
	KeepRecentTokens                *int     `json:"keep_recent_tokens"`
	MinMessages                     *int     `json:"min_messages"`
	SummaryTimeoutSeconds           *int     `json:"summary_timeout_seconds"`
	SummaryFirstTokenTimeoutSeconds *int     `json:"summary_first_token_timeout_seconds"`
	SummaryMaxRetries               *int     `json:"summary_max_retries"`
	MaxSummaryInputTokens           *int     `json:"max_summary_input_tokens"`
}

// IsEmpty reports whether the patch would change nothing. A body carrying no
// recognised key is rejected by the handler rather than accepted as a no-op
// write, which would still fire OnConfigSaved and rewrite the config file.
func (p CompactConfigPatch) IsEmpty() bool {
	return p.Enabled == nil &&
		p.SummaryProvider == nil &&
		p.SummaryModel == nil &&
		p.TokenThreshold == nil &&
		p.MaxInputTokens == nil &&
		p.KeepRecentTurns == nil &&
		p.KeepRecentTokens == nil &&
		p.MinMessages == nil &&
		p.SummaryTimeoutSeconds == nil &&
		p.SummaryFirstTokenTimeoutSeconds == nil &&
		p.SummaryMaxRetries == nil &&
		p.MaxSummaryInputTokens == nil
}

// applyTo writes the present keys onto dst. A nil field is left alone, so an
// explicit "" or 0 (the model picker's "Clear", a threshold reset) still lands.
func (p CompactConfigPatch) applyTo(dst *CompactConfig) {
	if p.Enabled != nil {
		dst.Enabled = *p.Enabled
	}
	if p.SummaryProvider != nil {
		dst.SummaryProvider = *p.SummaryProvider
	}
	if p.SummaryModel != nil {
		dst.SummaryModel = *p.SummaryModel
	}
	if p.TokenThreshold != nil {
		dst.TokenThreshold = *p.TokenThreshold
	}
	if p.MaxInputTokens != nil {
		dst.MaxInputTokens = *p.MaxInputTokens
	}
	if p.KeepRecentTurns != nil {
		dst.KeepRecentTurns = *p.KeepRecentTurns
	}
	if p.KeepRecentTokens != nil {
		dst.KeepRecentTokens = *p.KeepRecentTokens
	}
	if p.MinMessages != nil {
		dst.MinMessages = *p.MinMessages
	}
	if p.SummaryTimeoutSeconds != nil {
		dst.SummaryTimeoutSeconds = *p.SummaryTimeoutSeconds
	}
	if p.SummaryFirstTokenTimeoutSeconds != nil {
		dst.SummaryFirstTokenTimeoutSeconds = *p.SummaryFirstTokenTimeoutSeconds
	}
	if p.SummaryMaxRetries != nil {
		dst.SummaryMaxRetries = *p.SummaryMaxRetries
	}
	if p.MaxSummaryInputTokens != nil {
		dst.MaxSummaryInputTokens = *p.MaxSummaryInputTokens
	}
}

// Git pull reconcile strategies. git >= 2.33 refuses a divergent `git pull`
// when neither the command line nor pull.rebase/pull.ff/branch.<name>.rebase
// says how to reconcile ("fatal: Need to specify how to reconcile divergent
// branches"), so ocode always passes one of these flags explicitly.
const (
	GitPullStrategyRebase = "rebase"
	GitPullStrategyMerge  = "merge"
)

// GitConfig holds repository behaviour shared by every ocode surface that runs
// git (the TUI Git tab and the web/desktop Git tab), so one setting covers both
// and also remote projects: ocode passes the flag to the host instead of
// relying on that host's git config.
type GitConfig struct {
	// PullStrategy is how `git pull` reconciles divergent branches: "rebase"
	// (the default — rewrites local commits onto upstream) or "merge"
	// (creates a merge commit, i.e. `--no-rebase`). An empty value means the
	// default, so an in-memory OcodeConfig built by an older caller keeps
	// working.
	PullStrategy string `json:"pull_strategy"`
}

func defaultGitConfig() GitConfig {
	return GitConfig{PullStrategy: GitPullStrategyRebase}
}

// withDefaults resolves an unset strategy to the rebase default.
func (c GitConfig) withDefaults() GitConfig {
	if strings.TrimSpace(c.PullStrategy) == "" {
		return defaultGitConfig()
	}
	return c
}

// NormalizeGitConfig fills an unset strategy with the default. Unlike a raw
// field read it never yields an empty strategy, so callers can rely on
// PullFlag without a zero-value guard.
func NormalizeGitConfig(cfg GitConfig) GitConfig {
	return cfg.withDefaults()
}

// Validate rejects an unknown strategy rather than silently rebasing: a typo in
// ocodeconfig.json is a configuration error the user can see and fix.
func (c GitConfig) Validate() error {
	switch c.withDefaults().PullStrategy {
	case GitPullStrategyRebase, GitPullStrategyMerge:
		return nil
	}
	return fmt.Errorf("git.pull_strategy must be %q or %q", GitPullStrategyRebase, GitPullStrategyMerge)
}

// PullFlag is the reconcile flag `git pull` must carry. It is always explicit:
// the point of the setting is that ocode answers git's question instead of
// leaving it to the repository's (or the remote host's) git config.
func (c GitConfig) PullFlag() string {
	if c.withDefaults().PullStrategy == GitPullStrategyMerge {
		return "--no-rebase"
	}
	return "--rebase"
}

const (
	ChatVerbosityFull     = "full"
	ChatVerbosityBalanced = "balanced"
	ChatVerbosityQuiet    = "quiet"

	ChatDisplayPreset    = "preset"
	ChatDisplayExpanded  = "expanded"
	ChatDisplayCollapsed = "collapsed"
	// ChatDisplayAuto is valid only for latest_thinking: expanded while the
	// turn has no answer text yet, collapsed once answer text starts.
	ChatDisplayAuto = "auto"

	// plan_panel is not an expanded/collapsed override: it chooses how the
	// chat's plan panel starts. "collapsed" starts folded; a number starts open
	// showing at most that many rows; "all" starts open with every row.
	ChatPlanPanelCollapsed = "collapsed"
	ChatPlanPanel5         = "5"
	ChatPlanPanel10        = "10"
	ChatPlanPanelAll       = "all"
)

// ChatVerbosityOverrides controls individual rendered message categories. An
// empty value is treated as ChatDisplayPreset for in-memory configs created by
// older callers; the on-disk decoder distinguishes an omitted field from an
// explicitly invalid value before applying it.
type ChatVerbosityOverrides struct {
	OlderThinking   string `json:"older_thinking"`
	LatestThinking  string `json:"latest_thinking"`
	ToolCalls       string `json:"tool_calls"`
	ToolOutput      string `json:"tool_output"`
	ActivityNotices string `json:"activity_notices"`
	PlanPanel       string `json:"plan_panel"`
}

// ChatVerbosityConfig stores the user's presentation intent. It never changes
// the persisted transcript or the model-facing conversation context.
type ChatVerbosityConfig struct {
	Preset    string                 `json:"preset"`
	Overrides ChatVerbosityOverrides `json:"overrides"`
}

// AppearanceConfig is the appearance selection read by the web/desktop SPA.
// It is not consumed by the TUI yet: the TUI still themes itself from
// `tui.theme`, and nothing in ocode's TUI reads this block.
//
// ColorTheme and IconTheme are either empty (use the built-in default), a
// VS Code theme id of the form `vscode:<publisher>.<extension>/<variant>`, or —
// for a historical colour theme — a built-in theme name. Existence is NOT
// validated here: this package must stay usable without a filesystem scan, and
// spec §13 requires an unresolvable colour theme to degrade to tui.theme then
// tokyonight with a warning rather than to fail the load. The server validates
// existence before persisting a settings write.
type AppearanceConfig struct {
	ColorTheme         string   `json:"color_theme"`
	IconTheme          string   `json:"icon_theme"`
	ExtraExtensionDirs []string `json:"extra_extension_dirs"`
}

// UnmarshalJSON rejects an unknown override category instead of silently
// dropping it. Omitted categories stay empty so withDefaults can apply
// "preset"; an explicit null is rejected as an invalid value.
func (o *ChatVerbosityOverrides) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return fmt.Errorf("chat verbosity overrides must be an object")
	}
	var raw map[string]*string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	next := ChatVerbosityOverrides{}
	for name, value := range raw {
		dst := chatVerbosityOverrideField(&next, name)
		if dst == nil {
			return fmt.Errorf("unknown override category: %s", name)
		}
		if value == nil {
			return fmt.Errorf("override category %s must be one of %s", name, chatOverrideChoices(name))
		}
		if !chatOverrideAllowed(name, *value) {
			return fmt.Errorf("override category %s must be one of %s", name, chatOverrideChoices(name))
		}
		*dst = *value
	}
	*o = next
	return nil
}

// ChatDisplayPolicy is the effective, renderer-facing form of a verbosity
// config. LatestThinking is expanded or collapsed, or "auto": expanded while the
// latest turn has no answer text yet, collapsed once answer text starts. The
// renderer evaluates "auto" per block; the resolver only picks the mode.
type ChatDisplayPolicy struct {
	OlderThinking  string `json:"older_thinking"`
	LatestThinking string `json:"latest_thinking"`
	ToolCalls      string `json:"tool_calls"`
	ToolOutput     string `json:"tool_output"`
	Notices        string `json:"notices"`
	Status         string `json:"status"`
}

func defaultChatVerbosityConfig() ChatVerbosityConfig {
	return ChatVerbosityConfig{
		Preset: ChatVerbosityFull,
		Overrides: ChatVerbosityOverrides{
			OlderThinking:   ChatDisplayPreset,
			LatestThinking:  ChatDisplayPreset,
			ToolCalls:       ChatDisplayPreset,
			ToolOutput:      ChatDisplayPreset,
			ActivityNotices: ChatDisplayPreset,
			PlanPanel:       ChatPlanPanel5,
		},
	}
}

// NormalizeChatVerbosityConfig fills omitted in-memory fields with their
// documented defaults. Explicit values are left untouched so Validate can
// reject them.
func NormalizeChatVerbosityConfig(cfg ChatVerbosityConfig) ChatVerbosityConfig {
	return cfg.withDefaults()
}

func (c ChatVerbosityConfig) withDefaults() ChatVerbosityConfig {
	if c.Preset == "" {
		c.Preset = ChatVerbosityFull
	}
	if c.Overrides.OlderThinking == "" {
		c.Overrides.OlderThinking = ChatDisplayPreset
	}
	if c.Overrides.LatestThinking == "" {
		c.Overrides.LatestThinking = ChatDisplayPreset
	}
	if c.Overrides.ToolCalls == "" {
		c.Overrides.ToolCalls = ChatDisplayPreset
	}
	if c.Overrides.ToolOutput == "" {
		c.Overrides.ToolOutput = ChatDisplayPreset
	}
	if c.Overrides.ActivityNotices == "" {
		c.Overrides.ActivityNotices = ChatDisplayPreset
	}
	if c.Overrides.PlanPanel == "" {
		c.Overrides.PlanPanel = ChatPlanPanel5
	}
	return c
}

func validChatVerbosityPreset(value string) bool {
	switch value {
	case ChatVerbosityFull, ChatVerbosityBalanced, ChatVerbosityQuiet:
		return true
	default:
		return false
	}
}

func validChatDisplayOverride(value string) bool {
	switch value {
	case ChatDisplayPreset, ChatDisplayExpanded, ChatDisplayCollapsed:
		return true
	default:
		return false
	}
}

// chatOverrideAllowed checks one category's value. Only latest_thinking also
// accepts "auto"; widening the shared check would let tool_calls="auto" through.
func chatOverrideAllowed(name, value string) bool {
	if name == "plan_panel" {
		switch value {
		case ChatPlanPanelCollapsed, ChatPlanPanel5, ChatPlanPanel10, ChatPlanPanelAll:
			return true
		default:
			return false
		}
	}
	if validChatDisplayOverride(value) {
		return true
	}
	return name == "latest_thinking" && value == ChatDisplayAuto
}

// chatOverrideChoices lists the legal values for one category in error messages.
func chatOverrideChoices(name string) string {
	if name == "plan_panel" {
		return fmt.Sprintf("%q, %q, %q, or %q", ChatPlanPanelCollapsed, ChatPlanPanel5, ChatPlanPanel10, ChatPlanPanelAll)
	}
	if name == "latest_thinking" {
		return fmt.Sprintf("%q, %q, %q, or %q", ChatDisplayPreset, ChatDisplayExpanded, ChatDisplayCollapsed, ChatDisplayAuto)
	}
	return fmt.Sprintf("%q, %q, or %q", ChatDisplayPreset, ChatDisplayExpanded, ChatDisplayCollapsed)
}

// chatVerbosityOverrideField resolves a wire category name to the in-memory
// field it controls. It returns nil for an unknown category so the decoder can
// reject it instead of silently dropping the value.
func chatVerbosityOverrideField(dst *ChatVerbosityOverrides, name string) *string {
	switch name {
	case "older_thinking":
		return &dst.OlderThinking
	case "latest_thinking":
		return &dst.LatestThinking
	case "tool_calls":
		return &dst.ToolCalls
	case "tool_output":
		return &dst.ToolOutput
	case "activity_notices":
		return &dst.ActivityNotices
	case "plan_panel":
		return &dst.PlanPanel
	default:
		return nil
	}
}

// Validate checks a config after applying defaults for omitted in-memory
// fields. Explicit invalid values are rejected before any save is attempted.
func (c ChatVerbosityConfig) Validate() error {
	c = c.withDefaults()
	if !validChatVerbosityPreset(c.Preset) {
		return fmt.Errorf("chat_verbosity.preset must be one of %q, %q, or %q", ChatVerbosityFull, ChatVerbosityBalanced, ChatVerbosityQuiet)
	}
	overrides := []struct {
		name  string
		value string
	}{
		{"older_thinking", c.Overrides.OlderThinking},
		{"latest_thinking", c.Overrides.LatestThinking},
		{"tool_calls", c.Overrides.ToolCalls},
		{"tool_output", c.Overrides.ToolOutput},
		{"activity_notices", c.Overrides.ActivityNotices},
		{"plan_panel", c.Overrides.PlanPanel},
	}
	for _, override := range overrides {
		if !chatOverrideAllowed(override.name, override.value) {
			return fmt.Errorf("chat_verbosity.overrides.%s must be one of %s", override.name, chatOverrideChoices(override.name))
		}
	}
	return nil
}

func resolveChatDisplayOverride(value, presetValue string) string {
	if value == "" || value == ChatDisplayPreset {
		return presetValue
	}
	return value
}

// ResolveChatVerbosityPolicy converts persisted intent into the effective
// renderer policy. The latest thinking block is configurable like the others.
func ResolveChatVerbosityPolicy(cfg ChatVerbosityConfig) (ChatDisplayPolicy, error) {
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return ChatDisplayPolicy{}, err
	}

	olderThinking := ChatDisplayExpanded
	latestThinking := ChatDisplayExpanded
	toolCalls := ChatDisplayExpanded
	toolOutput := ChatDisplayExpanded
	notices := ChatDisplayExpanded
	switch cfg.Preset {
	case ChatVerbosityBalanced:
		// Balanced hides older thinking AND tool-call details; tool output
		// stays expanded (with the render-time 20-line tail preview) and each
		// activity notice stays inline.
		olderThinking = ChatDisplayCollapsed
		toolCalls = ChatDisplayCollapsed
	case ChatVerbosityQuiet:
		olderThinking = ChatDisplayCollapsed
		latestThinking = ChatDisplayAuto
		toolCalls = ChatDisplayCollapsed
		toolOutput = ChatDisplayCollapsed
		notices = ChatDisplayCollapsed
	}

	return ChatDisplayPolicy{
		OlderThinking:  resolveChatDisplayOverride(cfg.Overrides.OlderThinking, olderThinking),
		LatestThinking: resolveChatDisplayOverride(cfg.Overrides.LatestThinking, latestThinking),
		ToolCalls:      resolveChatDisplayOverride(cfg.Overrides.ToolCalls, toolCalls),
		ToolOutput:     resolveChatDisplayOverride(cfg.Overrides.ToolOutput, toolOutput),
		Notices:        resolveChatDisplayOverride(cfg.Overrides.ActivityNotices, notices),
		Status:         ChatDisplayExpanded,
	}, nil
}

// BrowserConfig configures the embedded headless-Chrome browser mode
// (internal/browse/cdp). ChromePath is an optional explicit path to the Chrome
// binary; IdleTimeoutMinutes is how long the shared Chrome process stays
// alive with zero active targets before it is reaped and relaunched lazily.
// ScreencastQuality is the JPEG quality (1-100) for CDP Page.startScreencast
// frames; higher is sharper text at the cost of bandwidth. 0 means default.
//
// HTR fields configure the HTR NControl companion (cross-platform):
// HTREnabled turns on the supervised `htrcli serve` daemon + extension
// preload; HTRExtensionPath is the unpacked MV3 extension directory
// (must contain manifest.json, e.g. the how-to-recorder build output);
// HTRCliPath is an optional explicit path to the htrcli binary (else
// HTRCLI_PATH/OCODE_HTRCLI_PATH env, then PATH); HTRPort is the daemon
// HTTP port (0 means the managed 3846 default).
// HTRSocketPath and HTRNativeHostName are optional development overrides. The
// defaults are deliberately namespaced away from a user's standalone htrcli.
//
// HTRShared selects the shared daemon (true, the default): one `htrcli serve`
// that serves both ocode's embedded browser and the user's own extension, whose
// coordinates are read from htrcli's own config rather than invented here. false
// is the rollback path — today's private, ocode-managed 3846 daemon, unchanged.
// HTRToken is the escape hatch for a bearer token ocode cannot read from
// htrcli's config; empty means "read htrcli's config".
type BrowserConfig struct {
	ChromePath         string `json:"chrome_path"`
	IdleTimeoutMinutes int    `json:"idle_timeout_minutes"`
	ScreencastQuality  int    `json:"screencast_quality"`
	HTREnabled         bool   `json:"htr_enabled"`
	HTRExtensionPath   string `json:"htr_extension_path"`
	HTRCliPath         string `json:"htrcli_path"`
	HTRPort            int    `json:"htr_port"`
	HTRSocketPath      string `json:"htr_socket_path"`
	HTRNativeHostName  string `json:"htr_native_host_name"`
	HTRShared          bool   `json:"htr_shared"`
	HTRToken           string `json:"htr_token"`
	// HTRRemoteAutoStart opens the htrcli reverse forward to an SSH remote
	// host whenever the Port forwards panel lists that host and the forward is
	// not live. Default true.
	HTRRemoteAutoStart bool `json:"htr_remote_autostart"`
	NoSandbox          bool `json:"no_sandbox"`
	// RemoteDebugging exposes a Chrome DevTools remote-debugging port on
	// 127.0.0.1 (ephemeral, read back from DevToolsActivePort) in addition to
	// the --remote-debugging-pipe ocode drives. Loopback-only, on by default.
	RemoteDebugging bool `json:"remote_debugging"`
}

// DefaultBrowserConfig returns the canonical embedded-browser defaults. Callers
// that start the browser outside the normal config load path must use this so
// HTR remains enabled by default and all runtime overrides have one source.
func DefaultBrowserConfig() BrowserConfig {
	return defaultOcodeConfig().Browser
}

func validHTRNativeHostName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && name != "com.htrcontrol.host" && strings.HasPrefix(name, "com.ocode.") && !strings.ContainsAny(name, `/\\`)
}

// TTSConfig stores the shared web/desktop speech selection. Browser Native is
// the default and is intentionally implemented in the browser; local engines
// remain visible in the selector even when their manifest is unavailable.
// ModelVoice maps model identifiers to voice overrides for that model.
// When a model has a voice override, it takes precedence over the engine's
// default voice from the manifest.
type TTSConfig struct {
	Engine     string            `json:"engine"`
	Voice      string            `json:"voice,omitempty"`
	Mode       string            `json:"mode"`
	ModelVoice map[string]string `json:"model_voice,omitempty"`
}

// DefaultScreencastQuality is the default CDP screencast JPEG quality.
// 70 (the old hardcoded value) smeared small text; 85 is visibly sharper
// at roughly 2x the per-frame bytes.
const DefaultScreencastQuality = 85

// NormalizeScreencastQuality clamps q into Chrome's accepted 1-100 range,
// mapping 0 (unset) to the default.
func NormalizeScreencastQuality(q int) int {
	if q == 0 {
		return DefaultScreencastQuality
	}
	if q < 1 {
		return 1
	}
	if q > 100 {
		return 100
	}
	return q
}

const (
	EditorModeExternal   = "external"
	EditorModeTmuxSplit  = "tmux-split"
	EditorModeTmuxWindow = "tmux-window"

	// IDEMode values control the /ide VS Code integration.
	IDEModeOff    = "off"
	IDEModeClaude = "claude"
)

type AdvisorConfig struct {
	Enabled  bool   `json:"enabled"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// ClaudeCode uses the Claude Code CLI (claude -p) as the advisor backend
	// instead of an LLM API client. The model field holds the Anthropic model
	// name (e.g. "claude-sonnet-4-6") passed to claude --model.
	ClaudeCode bool `json:"claude_code,omitempty"`
	// Checkpoints lists loop-enforced advisor consultations, applied by the
	// agent loop (not left to the model's discretion). The values are:
	//   "plan" — review the first write batch, while the approach is still
	//            cheap to correct. Not gated by the advisor_gate judge.
	//   "done" — the advisor_gate judge decides whether a review is worth
	//            running, both before the agent's final answer and before a
	//            git commit executes. An empty list disables every checkpoint.
	// Checkpoints only fire when the advisor is enabled and the checkpoint
	// is listed. The advisor model is resolved with a built-in default
	// fallback, so absence of an explicit model does not disable checkpoints.
	Checkpoints []string `json:"checkpoints"`
}

// PluginsConfig gates opt-in builtin tools that ship disabled by default.
// Toggled at runtime via `/plugin enable|disable <name>` and persisted here.
type PluginsConfig struct {
	// AST enables the opt-in "ast_grep" structural search/rewrite tool (which
	// shells out to the ast-grep CLI). The LSP-backed semantic "ast" tool is
	// registered separately and is always on when a language server is present.
	AST bool `json:"ast"`
}

// NormalizeAdvisorCheckpoints canonicalizes a stored trigger list. "plan" is
// the design trigger (a review of the first write batch) and "done" is the
// completion trigger; both are valid and fire at their respective moments.
// Blanks and duplicates are dropped. A nil list stays nil (unset) and an
// explicitly empty list stays empty (all checkpoints off).
func NormalizeAdvisorCheckpoints(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, name := range in {
		name = strings.TrimSpace(name)
		if strings.EqualFold(name, "plan") {
			name = "plan"
		}
		if name == "" || slices.Contains(out, name) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// SkillsConfig records which discovered skills the user switched off.
//
// A disabled skill is not DISCOVERABLE: it is absent from the base-prompt skill
// catalog, the discovery corpus, the Kaizen digest block, the skills-as-slash
// commands list and the context-budget breakdown. It is also fully off for the
// agent: the skill/load_skill tool refuses to resolve it.
//
// Two independent lists give the layering the sidebar exposes:
//
//   - Disabled hides a skill.
//   - Enabled force-enables one, overriding a Disabled entry from EITHER scope.
//
// The global lists live in ocodeconfig.json; a project may override them in
// .ocode/settings.json under the same "skills" key (see skill_prefs.go for the
// exact set algebra). Empty lists are the default, so an untouched install
// behaves exactly as before.
//
// Already-attached skill bodies are deliberately NOT retracted: disabling only
// governs what may be discovered from then on ("those already included just let
// it be").
type SkillsConfig struct {
	Disabled []string `json:"disabled,omitempty"`
	Enabled  []string `json:"enabled,omitempty"`
}

// SecurityConfig holds security-related settings.
// DiscoveryConfig gates the opt-in discovery-based skill/MCP retrieval
// feature. When Enabled is false, the rest of the block is ignored and
// behavior is byte-identical to a build without discovery support.
type DiscoveryConfig struct {
	Enabled          bool
	EmbeddingModel   string
	EmbeddingBackend string // "http" | "local"
	LocalModelStatus string // none | downloading | ready
	// LocalServerURL, when set, is the OpenAI-compatible base URL of an
	// already-running embed server (LM Studio, user-built llama-server, etc.)
	// that the local backend should adopt instead of downloading and spawning
	// its own. The probe validates the /v1/models response shape. Empty means
	// "use the bundled server on the manifest port and download if needed".
	LocalServerURL string
	PinnedSkills   []string
	// IgnorePaths is a list of path prefixes (relative to the work dir) that the
	// markdown discovery walker will skip. Supports both plain prefixes and glob
	// patterns (matched via filepath.Match against the repo-relative slash path).
	// The built-in defaults always include skills/, .opencode/, .claude/, .qwen/,
	// .agent/, .pnpm/, node_modules/, vendor/, .git/, dist/, build/, and target/.
	IgnorePaths []string
	// JudgeModel is the decision-judge model for the discovery relevance judge —
	// a full provider/model id. It is deliberately SEPARATE from EmbeddingModel:
	// that one picks the embedder, this one picks the judge, and conflating them
	// would make "make discovery cheaper" ambiguous between the two.
	JudgeModel string
}

// JudgeModelConfig is the decision-judge model selection for one judge call site.
// One exists per slot so a user can point, say, the permission judge at a
// different backend than the egress guard without touching the others.
//
// JudgeModel is a full provider/model id ("typesafe/jev-1.16.0",
// "cloudflare-workers/@cf/cloudflare/clef-flash"). It defaults to
// defaultJudgeModel, the constant these judges used before per-slot
// selection existed.
type JudgeModelConfig struct {
	JudgeModel string
}

// defaultJudgeModel is the incumbent decision backend every judge slot falls back
// to. It is the pinned versioned id, not the movable "jev-latest" alias: the
// alias points at whatever TypeSafe last declared stable, so an upstream bump
// would move every judge's model (and its tuned confidence floors) silently.
// Keep this in step with the identical constant in internal/agent/decider.go.
const defaultJudgeModel = "typesafe/jev-1.16.0"

// applyJudgeModelConfig writes a slot's judge model only when the file value is
// non-blank.
//
// A blank judge_model must NOT clear the slot. Clearing it would resolve to no
// client and silently DISABLE a judge the user never touched. Disabling fails
// open (candidates are kept), so it is not a safety problem — but it is invisible,
// and the user has no way to notice or undo it. Leave the default in place.
func applyJudgeModelConfig(dst *string, v string) {
	if v = strings.TrimSpace(v); v != "" {
		*dst = v
	}
}

// defaultJudgeModelConfig is the single place a judge slot's default is defined.
// It is a named resolver rather than an inline literal at each use so there is
// one thing to change if the incumbent ever moves.
func defaultJudgeModelConfig() JudgeModelConfig {
	return JudgeModelConfig{JudgeModel: defaultJudgeModel}
}

// DefaultJudgeModel returns the decision backend every judge slot falls back to
// when nothing is configured. Exported so other packages (the Pulse activation
// gate's status tools) report the same value instead of repeating the literal.
func DefaultJudgeModel() string { return defaultJudgeModel }

// DefaultLoopStuckThresholdMinutes is the per-turn lapsed-time threshold after
// which the stuck-loop detector starts asking its decision judge. Exported so
// the agent package and the Settings limits endpoint read the same default.
const DefaultLoopStuckThresholdMinutes = 30

// LocalModelConfig is one user-registered local chat/completion model
// instance (see internal/discovery/instances.go). MaxParallel is the number
// of concurrent request slots (1 or 2) the running server process is
// launched with. ContextSize is the llama-server --ctx-size passed at
// launch, in tokens; 0 means "loaded from model" (llama.cpp's own
// convention), i.e. no cap — the model's full native trained context.
// Uncapped defaults are what let a long-context GGUF (e.g. a 256k-context
// model) balloon its KV cache to tens of GB on startup with a single slot.
//
// Port is the TCP port the model's chat server listens on. It is assigned
// once at registration (see assignLocalModelPorts), persisted here, and never
// changes, so registering or deleting another model cannot move it.
type LocalModelConfig struct {
	Enabled     bool `json:"enabled"`
	MaxParallel int  `json:"max_parallel"`
	ContextSize int  `json:"context_size"`
	Port        int  `json:"port,omitempty"`
}

// LocalModelPortRangeStart and LocalModelPortRangeSize reserve
// LocalModelPortRangeStart .. LocalModelPortRangeStart+LocalModelPortRangeSize-1
// for locally-managed chat/completion model servers (separate from the
// embedder's fixed port 11457 in internal/discovery/localserver.go).
const (
	LocalModelPortRangeStart = 11458
	LocalModelPortRangeSize  = 256
)

// DefaultLocalChatContextSize is the --ctx-size a newly-registered local
// chat model gets, bounding KV cache instead of inheriting the model's full
// native trained context (see LocalModelConfig.ContextSize).
const DefaultLocalChatContextSize = 20000

type SecurityConfig struct {
	Redaction RedactionConfig `json:"redaction"`
}

// RedactionConfig controls the secret redaction feature.
type RedactionConfig struct {
	Enabled          bool     `json:"enabled"`
	Model            string   `json:"model"`
	BaseURL          string   `json:"base_url"`                    // base URL of the local model server (e.g. http://localhost:11434)
	FailMode         string   `json:"fail_mode"`                   // "block" or "warn"
	Mode             string   `json:"mode"`                        // "lenient" (default when enabled) or "full"; governs typed-user-message LLM aggressiveness
	AllowRemoteTier2 bool     `json:"allow_remote_tier2"`          // allow non-local endpoints for tier-2 scanner
	SkipLLMIfClean   *bool    `json:"skip_llm_if_clean,omitempty"` // DEPRECATED: use Mode; nil = derive from Mode
	CustomWords      []string `json:"custom_words"`
	PIICategories    []string `json:"pii_categories"` // opt-in PII categories; all off when empty
}

type OcodeConfig struct {
	Compact     CompactConfig
	Advisor     AdvisorConfig
	Permissions PermissionConfig
	Plugins     PluginsConfig
	Browser     BrowserConfig
	TTS         TTSConfig
	STT         STTConfig
	// UpstashBox holds the non-secret Upstash Box account list and default
	// backend. API keys are in auth.json, never here. See upstash_box_config.go.
	UpstashBox    UpstashBoxConfig
	ChatVerbosity ChatVerbosityConfig
	// Appearance is the colour/icon theme selection and the extra extension
	// roots the discovery scan adds. Persisted under ocodeconfig.json's
	// "appearance" key.
	Appearance AppearanceConfig
	// Git is repository behaviour shared by the TUI and web/desktop Git tabs.
	Git GitConfig
	// QuickActions is the composer strip. It is seeded in memory by
	// defaultOcodeConfig when the key is absent, so an untouched install
	// renders the three starters without anything on disk.
	QuickActions QuickActionsConfig
	// Wallpaper holds the chat background wallpaper selection
	// (enabled, light/dark image IDs, auto/manual mode).
	Wallpaper wallpaper.WallpaperConfig
	// ExternalPlugins holds installable/loadable plugin packages (source,
	// dir, ref, enabled) such as the "orchestrator" plugin. Distinct from
	// PluginsConfig, which only gates built-in opt-in tools. Persisted under
	// ocodeconfig.json's "external_plugins" key — this is the source of
	// truth for external plugins; opencode.json's legacy "plugins" key is
	// only consulted as a one-time migration fallback.
	ExternalPlugins map[string]PluginConfig
	// LocalModels holds registered local chat/completion model instances
	// (see /localmodel), keyed by model id (e.g. "local/bonsai-8b-1bit").
	// Distinct from Discovery, which only covers the embedding model.
	LocalModels map[string]LocalModelConfig
	// LocalAPI is the loopback OpenAI/Anthropic-compatible gateway over the
	// registered local models (internal/server/local_gateway.go). Its key is
	// a credential and lives in the auth store, never here.
	LocalAPI  LocalAPIConfig
	Security  SecurityConfig
	Discovery DiscoveryConfig
	// Skills is the global enable/disable layer for discovered skills; a
	// project's .ocode/settings.json may override it. See SkillsConfig.
	Skills SkillsConfig
	// DocSearch, Search, NetworkGuard and ContentGuard select the decision-judge
	// model for one judge call site each. They are separate fields rather than one
	// shared judge setting because doc_search and Search used to share discovery's
	// client, and un-sharing them is the point: each judge can now be moved
	// independently.
	DocSearch    JudgeModelConfig
	Search       JudgeModelConfig
	NetworkGuard JudgeModelConfig
	ContentGuard JudgeModelConfig
	// Goal selects the decision-judge model that decides whether a /goal condition is met.
	Goal JudgeModelConfig
	// AdvisorGate selects the decision-judge model that decides whether an advisor
	// review is worth running (end of turn and before a commit).
	AdvisorGate JudgeModelConfig
	// BrowserRun selects the decision-judge model for the browser_run tool's step loop.
	BrowserRun JudgeModelConfig
	// MemoryEnabled toggles injection of the ocode-mem skill and memory files
	// into the agent prompt.
	MemoryEnabled bool
	// DocPromptEnabled toggles injection of a documentation-first development
	// prompt into the agent's system prompt so it reads existing docs before
	// implementing and updates them afterward.
	DocPromptEnabled bool
	// SuggestedResponsesEnabled toggles injection of the suggested-responses
	// prompt fragment. When on, the agent ends its reply with a machine-readable
	// block of up to five follow-up options the UI renders as one-click
	// suggestions under the composer. Default ON: the suggestions are the
	// difference between a dead-ended transcript and an obvious next step.
	//
	// Deliberately NOT part of ProfileDelta: it is a machine-level presentation
	// preference, not a model/provider capability, so switching profiles must
	// never silently turn the suggestions on or off.
	SuggestedResponsesEnabled bool
	// CommunicationStyleEnabled toggles injection of the agent communication and
	// style standard (ASD-STE100 structural constraints plus software-domain
	// overrides) into the primary agent's system prompt. Default ON.
	//
	// Deliberately NOT part of ProfileDelta, for the same reason as
	// SuggestedResponsesEnabled: it is a machine-level presentation preference,
	// so switching profiles must never silently turn it on or off.
	CommunicationStyleEnabled bool
	// PreferenceMemoryEnabled toggles the preference-memory prompt fragment: how
	// to record the user's standing preferences into CLAUDE.md files, and the
	// global preference file's content. Default OFF (opt-in).
	//
	// Deliberately NOT part of ProfileDelta, like CommunicationStyleEnabled: it
	// is a machine-level preference, so switching profiles must never silently
	// turn it on or off.
	PreferenceMemoryEnabled bool
	// AutoShareOnStart starts the tailscale share exposure automatically when
	// the desktop app boots, instead of waiting for the user to open the Share
	// dialog. Default OFF: it publishes this instance to the tailnet, so it
	// must be an explicit opt-in.
	//
	// Deliberately NOT part of ProfileDelta: boot-time network exposure is a
	// property of the machine, not of a model/provider profile, so switching
	// profiles must never silently publish or un-publish the instance.
	AutoShareOnStart bool
	// MCPAccessEnabled lets an outside AI tool reach this app through
	// `ocode mcp serve` (read, message, approve sessions). Default ON: an absent
	// key means enabled, and only an explicit false turns it off. Read fresh
	// from disk by MCPAccessEnabled() on every call, so a toggle applies
	// without a restart.
	//
	// Deliberately NOT part of ProfileDelta: it is a machine-level access
	// setting, so switching profiles must never silently open or close it.
	MCPAccessEnabled bool
	// MCPCloudEnabled opts this machine into the public HTTPS cloud-connector
	// relay (kakiit long-poll). Default OFF: an explicit opt-in, because tool
	// calls then transit the hub. Enforced together with MCPAccessEnabled.
	MCPCloudEnabled bool
	// MCPLogRetentionDays is how many days the MCP traffic log
	// (internal/mcplog) keeps rows. Default DefaultMCPLogRetentionDays; the
	// stored value is never below 1 (see normalizeMCPLogRetentionDays).
	MCPLogRetentionDays int
	// ProfileDebug toggles verbose profile debugging to the log tab, emitting
	// the active profile and its effective overrides (model, provider, creds,
	// mcp, etc.) when a session is built or the profile switches. Default
	// off.
	ProfileDebug bool
	// TerminalScrollbackLines controls how many lines xterm.js retains for the
	// interactive terminal. Values are normalized to the supported range when
	// config is loaded; zero means use DefaultTerminalScrollbackLines.
	TerminalScrollbackLines int
	// TerminalFontFamily overrides the interactive terminal's font stack.
	// Empty means use the frontend's built-in default monospace stack.
	TerminalFontFamily string
	// TerminalFontSize overrides the interactive terminal's font size in px.
	// Zero means use DefaultTerminalFontSize.
	TerminalFontSize int
	// TerminalShell overrides which shell binary the interactive terminal
	// starts. Empty means use $SHELL, falling back to /bin/sh.
	TerminalShell string
	// TerminalAppearanceSource selects where the interactive terminal's font
	// and colours come from: "ghostty" (default) follows the user's Ghostty
	// configuration on the machine running the server; "ocode" uses the
	// Terminal* settings below. A missing Ghostty config always falls back to
	// the ocode settings, and the API reports which one actually applied.
	TerminalAppearanceSource string
	// TerminalCellWidthPercent / TerminalCellHeightPercent are cell-size DELTAS
	// applied when TerminalAppearanceSource is "ocode", matching Ghostty's
	// adjust-cell-width / adjust-cell-height: 100 means "no change", 110 adds
	// 10% to the measured cell. Zero means use the defaults.
	TerminalCellWidthPercent  float64
	TerminalCellHeightPercent float64
	// TerminalTheme is a Ghostty theme name applied when the source is "ocode"
	// (resolved from the same theme directories Ghostty uses). Empty keeps
	// ocode's built-in terminal palette.
	TerminalTheme        string
	ExtraAllowedPaths    []string
	Editor               string
	EditorMode           string
	IDEMode              string
	SmallModel           string
	SmallModelEnabled    bool
	RecapModel           string
	RecapModelEnabled    bool
	ExplorerModel        string
	ExplorerModelEnabled bool
	ContextModel         string
	ContextModelEnabled  bool
	// SpeechSummaryModel is the LLM that rewrites an assistant message into
	// spoken prose (code described, not read aloud) before TTS synthesises it.
	// Empty = fall back to the small model, then the main model.
	SpeechSummaryModel string
	// SpeechSummaryEnabled gates summarising before speech. Defaults to TRUE
	// (a fresh install gets spoken summaries); the speak UI's checkbox and the
	// sidebar row both flip it.
	SpeechSummaryEnabled bool
	AutoContinueEnabled  bool
	AutoContinueModel    string
	// PulseModel / PulseSystemPrompt configure the Pulse dashboard assistant
	// (docs/concepts/pulse-assistant.md). Empty PulseModel follows the default
	// chat model; empty PulseSystemPrompt uses the built-in prompt.
	PulseModel        string
	PulseSystemPrompt string
	// Prompts holds the user's refinements of built-in system prompts, keyed by
	// the catalog key in internal/agent/prompt_catalog.go. Prompt call sites read
	// them through ApplyPromptOverride (the process-wide store), not this field.
	Prompts map[string]PromptOverride
	// PulseActivationModel is the decision-judge model that gates whether a
	// stop indicator wakes the Pulse assistant (the assistant-authored activation
	// condition). Empty uses the default judge model (defaultJudgeModel).
	PulseActivationModel string
	// PulseAutoReceive makes the Pulse assistant automatically receive stop
	// indicators (turn done, permission ask, question ask, task complete) from
	// other sessions. Zero value (false) means off.
	PulseAutoReceive bool
	// PulseAutoGapMs is the quiet gap (ms) after the last stop indicator before
	// injecting a summary into the Pulse assistant. Zero means a default.
	PulseAutoGapMs int
	// PulseAutoCompact auto-comacts the Pulse assistant's own context when it
	// hits the token or pct threshold. Zero value means off.
	PulseAutoCompact bool
	// PulseCompactTokenThreshold is the token count at which auto-compaction
	// fires. Zero means default (250000).
	PulseCompactTokenThreshold int
	// PulseCompactPctThreshold is the percent of model context at which
	// auto-compaction fires. Zero means default (80).
	PulseCompactPctThreshold int
	CommitMsgModel           string
	CommitMsgPrompt          string
	TUI                      TUIConfig
	MaxSteps                 int `json:"max_steps,omitempty"`
	// MaxImageDim caps the longest edge (px) of an embedded image; larger
	// images are downscaled to fit, preserving aspect ratio. 0 means use the
	// agent package default (2000).
	MaxImageDim int `json:"image_max_dim,omitempty"`
	// RecapTimeoutSeconds controls the timeout for /recap summary generation.
	// Defaults to 120 if not configured.
	RecapTimeoutSeconds int `json:"recap_timeout_seconds,omitempty"`
	// UndoMaxAgeDelta is the number of agent step increments after which a
	// snapshot can no longer be undone by undo_file_change. Defaults to 4.
	UndoMaxAgeDelta int `json:"undo_max_age_delta,omitempty"`
	// MaxConcurrentAgents caps how many subagents (task tool dispatches) may
	// run at once; excess dispatches queue until a slot frees up. Defaults to
	// 2. 0 means unlimited.
	//
	// Access discipline (keep this invariant): the live limit is enforced by
	// AgentRunRegistry.SetMaxConcurrent / MaxConcurrent, which are
	// mutex-protected — that is the single source of truth at runtime. This
	// field is a plain int on purpose (JSON-serialized; atomic types would
	// break encoding/json), and its in-memory value is written ONLY from the
	// TUI event-loop goroutine in handleAgentsLimitCmd, which is queue-gated
	// while the agent is streaming — so a subagent's construction-time read of
	// this field (internal/agent/agent.go, SetMaxConcurrent) can never overlap
	// a write. Never read or write this field from a background goroutine;
	// route runtime limit changes through the registry instead.
	MaxConcurrentAgents int `json:"max_concurrent_agents"`
	// LoopStuckThresholdMinutes is the per-turn lapsed-time threshold (minutes)
	// after which the stuck-loop detector starts checking. Once the CURRENT
	// turn has been running this long, the agent loop asks the loop_stuck
	// decision judge whether the turn is stuck repeating itself; a confident
	// "stuck" verdict stops the turn with a notice. This is lapsed TURN time,
	// never total session age. Defaults to 30. 0 disables the detector
	// entirely. Negative values are normalized to the default at load.
	LoopStuckThresholdMinutes int `json:"loop_stuck_threshold_minutes,omitempty"`
	// LoopStuck selects the decision-judge model for the stuck-loop detector.
	// Like every other judge slot it defaults to defaultJudgeModel; a blank
	// or unconfigured backend simply disables the checks (fail open).
	LoopStuck JudgeModelConfig

	// UploadDir overrides the default directory used by the /upload and
	// /api/uploads endpoints. When empty, files are stored under
	// <workDir>/.ocode/uploads.
	UploadDir string `json:"upload_dir,omitempty"`
	// BackendURL overrides the API backend the web frontend connects to.
	// Empty means same-origin (existing behavior). Allowed values are
	// empty, http://localhost[:port], or http://127.0.0.1[:port]
	// (optional trailing slash normalized away). Local dev origins only —
	// config/auth sync goes through the separate /api/sync/* flow instead.
	BackendURL string `json:"backend_url,omitempty"`
	// SyncURL overrides the config/auth sync server (kakiit) this machine
	// talks to for the /api/sync/* device-login + push/pull flow. Empty
	// falls back to OCODE_SYNC_URL, then the production default
	// (https://hub.mercstudio.com). Unlike BackendURL, this never affects
	// general API routing — only internal/sync's client.
	SyncURL string `json:"sync_url,omitempty"`
	// FakeAgent selects which harness identity the LLM loop presents to
	// providers (User-Agent, OpenRouter attribution, Anthropic beta, etc.).
	// Default "ocode"; case-insensitive aliases accepted on write.
	// Switch via /fake-agent <name> (TUI), Settings > Backend (web), or
	// OCODE_FAKE_AGENT env override (not persisted).
	FakeAgent string `json:"fake_agent,omitempty"`
	// KakiitBaseURL overrides the kakiit LLM gateway root used by the
	// `kakiit/` provider (default https://hub.mercstudio.com/api/llm).
	// Empty falls back to KAKIIT_BASE_URL, then the production default.
	// Unlike sync_url (the config/auth sync server), this only affects the
	// LLM request path of the kakiit provider.
	KakiitBaseURL string `json:"kakiit_base_url,omitempty"`
	// Ocr holds the OCR tool configuration (backend, model, endpoint).
	// Backend accepts openai-compat, paddle, and the lmstudio alias.
	Ocr         ocr.OcrConfig     `json:"ocr"`
	ImageGen    ImageGenConfig    `json:"imagegen"`
	VideoGen    VideoGenConfig    `json:"videogen"`
	AudioGen    AudioGenConfig    `json:"audiogen"`
	ComputerUse ComputerUseConfig `json:"computer_use"`
	// SystemPermissions is the persisted on/off intent for the settings UI's
	// System Permissions section (macOS TCC grants + custom paths). Live grant
	// status is never stored here; internal/sysperm recomputes it and the
	// desktop shell reconciles it at startup.
	SystemPermissions sysperm.Config          `json:"system_permissions"`
	Profiles          map[string]ProfileDelta `json:"profiles,omitempty"`
	// DB holds saved database connections. Each URL is stored as an encrypted
	// envelope (see internal/dbconnect.SealURL); plaintext URLs are never written.
	DB    DBConfig `json:"db"`
	Extra map[string]json.RawMessage
}

const (
	DefaultTerminalScrollbackLines = 9999
	MinTerminalScrollbackLines     = 100
	MaxTerminalScrollbackLines     = 100000

	// DefaultTerminalFontSize is one point smaller than the pre-ghostty-web
	// default (13): with the default 10% cell-height increase the visual size
	// stays familiar while rows breathe. Users with an explicit
	// terminal_font_size are unaffected.
	DefaultTerminalFontSize = 12
	// Min and MaxTerminalFontSize match ghosttyconfig.MinFontSize/MaxFontSize on
	// purpose: one range for the rendered font size, whether it came from ocode's
	// settings or from the user's Ghostty config. `TestFontSizeRangeAgreesWithGhosttyParser`
	// guards the pairs.
	MinTerminalFontSize = 6
	MaxTerminalFontSize = 48
	// Terminal appearance defaults for the "ocode" source. Percentages are
	// deltas on the measured cell (100 = unchanged), like Ghostty's
	// adjust-cell-* options.
	DefaultTerminalCellWidthPercent  = 100.0
	DefaultTerminalCellHeightPercent = 110.0
	MinTerminalCellPercent           = 50.0
	MaxTerminalCellPercent           = 300.0
	// DefaultTerminalAppearanceSource follows the user's Ghostty config when
	// one exists; "ocode" pins the settings below instead.
	DefaultTerminalAppearanceSource = "ghostty"
)

// NormalizeTerminalFontSize applies the terminal font size default and bounds
// to values loaded from config or supplied by an API client.
func NormalizeTerminalFontSize(size int) int {
	if size <= 0 {
		return DefaultTerminalFontSize
	}
	if size < MinTerminalFontSize {
		return MinTerminalFontSize
	}
	if size > MaxTerminalFontSize {
		return MaxTerminalFontSize
	}
	return size
}

// NormalizeTerminalAppearanceSource maps the stored appearance source to a
// known value. Only "ocode" pins the settings below; everything else follows
// the Ghostty configuration (the default), so a corrupt value degrades to the
// documented default instead of disabling both paths.
func NormalizeTerminalAppearanceSource(source string) string {
	if strings.EqualFold(strings.TrimSpace(source), "ocode") {
		return "ocode"
	}
	return DefaultTerminalAppearanceSource
}

// NormalizeTerminalCellWidthPercent applies the "no change" default and bounds
// a width delta. 0 means "unset" because percentages are deltas: an explicit
// 0 is meaningless here.
func NormalizeTerminalCellWidthPercent(percent float64) float64 {
	return normalizeTerminalCellPercent(percent, DefaultTerminalCellWidthPercent)
}

// NormalizeTerminalCellHeightPercent applies the default cell-height delta
// (breathing room between rows) and bounds it.
func NormalizeTerminalCellHeightPercent(percent float64) float64 {
	return normalizeTerminalCellPercent(percent, DefaultTerminalCellHeightPercent)
}

func normalizeTerminalCellPercent(percent, fallback float64) float64 {
	if percent == 0 {
		return fallback
	}
	if percent < MinTerminalCellPercent {
		return MinTerminalCellPercent
	}
	if percent > MaxTerminalCellPercent {
		return MaxTerminalCellPercent
	}
	return percent
}

// storedTerminalCellPercent is the value a saver persists for a cell percentage.
// A default is stored as 0 ("unset"), so the writer omits it and the in-memory
// value always equals what is on disk.
func storedTerminalCellPercent(percent, fallback float64) float64 {
	normalized := normalizeTerminalCellPercent(percent, fallback)
	if normalized == fallback {
		return 0
	}
	return normalized
}

// NormalizeTerminalScrollbackLines applies the terminal scrollback default and
// bounds to values loaded from config or supplied by an API client.
func NormalizeTerminalScrollbackLines(lines int) int {
	if lines <= 0 {
		return DefaultTerminalScrollbackLines
	}
	if lines < MinTerminalScrollbackLines {
		return MinTerminalScrollbackLines
	}
	if lines > MaxTerminalScrollbackLines {
		return MaxTerminalScrollbackLines
	}
	return lines
}

type PermissionConfig struct {
	Mode  string                `json:"mode,omitempty"`
	Tools map[string]string     `json:"tools,omitempty"`
	Bash  BashPermissionConfig  `json:"bash,omitempty"`
	Auto  *AutoPermissionConfig `json:"auto,omitempty"`
	// AllowedHosts is the user-maintained list of hosts or URL prefixes the agent
	// may reach (fetch or open) without a permission prompt. A listed request is
	// not sent to the outbound-request judge; a text or frame-less find browser
	// read of its page is not content-scanned (the wider browser reads are covered
	// by ContentGuard.AllowedURLs). Entries are normalised: a hostname, a leading
	// "*." entry for every subdomain, or a host with a path prefix such as
	// "example.com/docs" that covers only that path and below. Only the host part
	// is lower-cased.
	AllowedHosts []string `json:"allowed_hosts,omitempty"`
	// ContentGuard holds the browser content-guardrail controls.
	ContentGuard *PermissionContentGuardConfig `json:"content_guard,omitempty"`
}

// PermissionContentGuardConfig holds permissions.content_guard. BrowserEnabled
// is a pointer so an absent key defaults to enabled; nil means true. AllowedURLs
// is a host/wildcard/URL-prefix list (same matching as allowed_hosts) that skips
// the content guard only for frame-less URL-carrying browser reads; it never
// grants permission or skips the outbound-network guard.
type PermissionContentGuardConfig struct {
	BrowserEnabled *bool    `json:"browser_enabled,omitempty"`
	AllowedURLs    []string `json:"allowed_urls,omitempty"`
}

// BrowserGuardEnabled reports whether the browser content guardrail is on. An
// absent config or absent BrowserEnabled defaults to true.
func (c *PermissionContentGuardConfig) BrowserGuardEnabled() bool {
	return c == nil || c.BrowserEnabled == nil || *c.BrowserEnabled
}

// Clone copies the config, including the pointer and URL list.
func (c *PermissionContentGuardConfig) Clone() *PermissionContentGuardConfig {
	if c == nil {
		return nil
	}
	out := &PermissionContentGuardConfig{AllowedURLs: append([]string(nil), c.AllowedURLs...)}
	if c.BrowserEnabled != nil {
		v := *c.BrowserEnabled
		out.BrowserEnabled = &v
	}
	return out
}

// AutoPermissionConfig holds the LLM auto-permission layer state, described in
// docs/superpowers/specs/2026-06-01-llm-auto-permission-design.md. The
// auto-permission layer is OFF by default; when enabled, the agent consults a
// configured small model to auto-grant or fall through to human Ask. The
// permission model can only `allow` or `ask`; it cannot emit a deny-override,
// cannot escalate the permission mode, and cannot widen past the static
// guardrails (hard-blocks remain deterministic and final).
type AutoPermissionConfig struct {
	Enabled                  bool   `json:"enabled,omitempty"`
	Model                    string `json:"model,omitempty"`
	AllowDestructive         bool   `json:"allow_destructive,omitempty"`
	Prompt                   string `json:"prompt,omitempty"`
	MaxContextBytes          int    `json:"max_context_bytes,omitempty"`
	MaxContextSources        int    `json:"max_context_sources,omitempty"`
	MaxContextLinesPerSource int    `json:"max_context_lines_per_source,omitempty"`
	// MinConfidence is the strict threshold an interpreter-execution effect
	// summary must meet for Go to auto-approve it (see the 2026-06-02 follow-up).
	MinConfidence float64     `json:"min_confidence,omitempty"`
	Grants        []AutoGrant `json:"grants,omitempty"`
	// RelaxedConcerns holds the concern categories the user has chosen NOT to
	// enforce (see agent.RelaxableConcerns for the catalog). A DENY whose only
	// named concern is in this list is converted to an allow, subject to Go's
	// deterministic guards (verifyAutoGrant). The set is negative on purpose:
	// the empty value means "everything enforced", so today's behaviour needs no
	// migration and a category added later defaults to enforced.
	RelaxedConcerns []string `json:"relaxed_concerns,omitempty"`
}

// ConcernRelaxed reports whether the user has switched off enforcement of one
// concern category. Nil-safe so callers need no nil check.
func (a *AutoPermissionConfig) ConcernRelaxed(key string) bool {
	if a == nil || key == "" {
		return false
	}
	for _, k := range a.RelaxedConcerns {
		if k == key {
			return true
		}
	}
	return false
}

type autoPermissionConfigFile struct {
	Enabled                  *bool       `json:"enabled"`
	Model                    *string     `json:"model"`
	AllowDestructive         *bool       `json:"allow_destructive"`
	Prompt                   *string     `json:"prompt"`
	MaxContextBytes          *int        `json:"max_context_bytes"`
	MaxContextSources        *int        `json:"max_context_sources"`
	MaxContextLinesPerSource *int        `json:"max_context_lines_per_source"`
	MinConfidence            *float64    `json:"min_confidence"`
	Grants                   []AutoGrant `json:"grants"`
	RelaxedConcerns          []string    `json:"relaxed_concerns"`
}

type permissionConfigFile struct {
	Mode         string                        `json:"mode,omitempty"`
	Tools        map[string]string             `json:"tools,omitempty"`
	Bash         BashPermissionConfig          `json:"bash,omitempty"`
	Auto         *autoPermissionConfigFile     `json:"auto,omitempty"`
	AllowedHosts []string                      `json:"allowed_hosts,omitempty"`
	ContentGuard *PermissionContentGuardConfig `json:"content_guard,omitempty"`
}

// AutoGrant is a typed, narrow, durable rule derived from a single tool/bash
// invocation. Auto-permission does not invent or widen rule scope; the model
// returns only a decision and reason, and Go derives one of these typed
// entries before persisting.
type AutoGrant struct {
	Kind              string          `json:"kind"`
	Tool              string          `json:"tool,omitempty"`
	NormalizedArgs    json.RawMessage `json:"normalized_args,omitempty"`
	NormalizedCommand string          `json:"normalized_command,omitempty"`
	Destructive       bool            `json:"destructive,omitempty"`
	Domain            string          `json:"domain,omitempty"`
	// Interpreter-execution grant fields (kind "interpreter_exact"). The durable
	// grant is keyed by normalized command + resolved entrypoint path + cwd +
	// source hash so path/flag/cwd changes do not silently reuse it.
	Language             string `json:"language,omitempty"`
	SourceMode           string `json:"source_mode,omitempty"`
	EntrypointPath       string `json:"entrypoint_path,omitempty"`
	EntrypointSHA256     string `json:"entrypoint_sha256,omitempty"`
	EmbeddedSourceSHA256 string `json:"embedded_source_sha256,omitempty"`
	CWD                  string `json:"cwd,omitempty"`
}

type BashPermissionConfig struct {
	Prefixes          map[string]string `json:"prefixes,omitempty"`
	AutoAllowPrefixes []string          `json:"auto_allow_prefixes,omitempty"`
	PrefixModes       map[string]string `json:"prefix_modes,omitempty"`
}

type compactConfigFile struct {
	Enabled                         *bool    `json:"enabled"`
	SummaryProvider                 *string  `json:"summary_provider"`
	SummaryModel                    *string  `json:"summary_model"`
	TokenThreshold                  *float64 `json:"token_threshold"`
	MaxInputTokens                  *int     `json:"max_input_tokens"`
	KeepRecentTurns                 *int     `json:"keep_recent_turns"`
	KeepRecentTokens                *int     `json:"keep_recent_tokens"`
	MinMessages                     *int     `json:"min_messages"`
	SummaryTimeoutSeconds           *int     `json:"summary_timeout_seconds"`
	SummaryFirstTokenTimeoutSeconds *int     `json:"summary_first_token_timeout_seconds"`
	SummaryMaxRetries               *int     `json:"summary_max_retries"`
	MaxSummaryInputTokens           *int     `json:"max_summary_input_tokens"`
}

type chatVerbosityOverridesFile map[string]*string

type chatVerbosityConfigFile struct {
	Preset    *string                     `json:"preset"`
	Overrides *chatVerbosityOverridesFile `json:"overrides"`
}

type tuiConfigFile struct {
	Theme         string            `json:"theme"`
	Mouse         *bool             `json:"mouse"`
	Scroll        float64           `json:"scroll_speed"`
	Keybinds      map[string]string `json:"keybinds"`
	LeaderTimeout int               `json:"leader_timeout"`
	Branchless    *bool             `json:"branchless"`
	ShowSidebar   *bool             `json:"show_sidebar"`
}

type advisorConfigFile struct {
	Enabled     *bool    `json:"enabled"`
	Provider    string   `json:"provider"`
	Model       string   `json:"model"`
	ClaudeCode  *bool    `json:"claude_code,omitempty"`
	Checkpoints []string `json:"checkpoints"`
}

type pluginsConfigFile struct {
	AST *bool `json:"ast"`
}

type redactionConfigFile struct {
	Enabled          *bool    `json:"enabled"`
	Model            *string  `json:"model"`
	BaseURL          *string  `json:"base_url"`
	FailMode         *string  `json:"fail_mode"`
	Mode             *string  `json:"mode"`
	AllowRemoteTier2 *bool    `json:"allow_remote_tier2,omitempty"`
	SkipLLMIfClean   *bool    `json:"skip_llm_if_clean,omitempty"`
	CustomWords      []string `json:"custom_words"`
	PIICategories    []string `json:"pii_categories"`
}

type securityConfigFile struct {
	Redaction redactionConfigFile `json:"redaction"`
}

type discoveryConfigFile struct {
	Enabled          *bool    `json:"enabled,omitempty"`
	EmbeddingModel   string   `json:"embedding_model,omitempty"`
	EmbeddingBackend string   `json:"embedding_backend,omitempty"`
	LocalModelStatus string   `json:"local_model_status,omitempty"`
	LocalServerURL   string   `json:"local_server_url,omitempty"`
	PinnedSkills     []string `json:"pinned_skills,omitempty"`
	IgnorePaths      []string `json:"ignore_paths,omitempty"`
	// JudgeModel selects the decision-judge model for the discovery relevance
	// judge. Distinct from embedding_model above, which selects the embedder.
	JudgeModel string `json:"judge_model,omitempty"`
}

// skillsConfigFile is the on-disk shape of the global skill enable/disable
// layer. The same shape is used by a project's .ocode/settings.json, so one
// decoder serves both scopes (see skill_prefs.go).
type skillsConfigFile struct {
	Disabled []string `json:"disabled,omitempty"`
	Enabled  []string `json:"enabled,omitempty"`
}

// Each judge_model field below selects the decision-judge model for ONE judge call
// site. All default to defaultJudgeModel.
//
// doc_search and search (code search) were previously served by the SAME client as
// discovery — all three called discoveryJudgeClient — so one key moved all three.
// They are now independent: setting discovery.judge_model no longer silently
// changes the other two.
type docSearchConfigFile struct {
	JudgeModel string `json:"judge_model,omitempty"`
}

type searchConfigFile struct {
	JudgeModel string `json:"judge_model,omitempty"`
}

type networkGuardConfigFile struct {
	JudgeModel string `json:"judge_model,omitempty"`
}

type contentGuardConfigFile struct {
	JudgeModel string `json:"judge_model,omitempty"`
}

type goalConfigFile struct {
	JudgeModel string `json:"judge_model,omitempty"`
}

type advisorGateConfigFile struct {
	JudgeModel string `json:"judge_model,omitempty"`
}

type browserRunConfigFile struct {
	JudgeModel string `json:"judge_model,omitempty"`
}

type loopStuckConfigFile struct {
	JudgeModel string `json:"judge_model,omitempty"`
}

// browserConfigFile is the on-disk mirror of BrowserConfig. Extensions is read
// purely to detect (and reject) the reserved-but-unimplemented key.
type browserConfigFile struct {
	ChromePath         string          `json:"chrome_path,omitempty"`
	IdleTimeoutMinutes *int            `json:"idle_timeout_minutes,omitempty"`
	ScreencastQuality  *int            `json:"screencast_quality,omitempty"`
	HTREnabled         *bool           `json:"htr_enabled,omitempty"`
	HTRRemoteAutoStart *bool           `json:"htr_remote_autostart,omitempty"`
	HTRExtensionPath   string          `json:"htr_extension_path,omitempty"`
	HTRCliPath         string          `json:"htrcli_path,omitempty"`
	HTRPort            *int            `json:"htr_port,omitempty"`
	HTRSocketPath      string          `json:"htr_socket_path,omitempty"`
	HTRNativeHostName  string          `json:"htr_native_host_name,omitempty"`
	HTRShared          *bool           `json:"htr_shared,omitempty"`
	HTRToken           string          `json:"htr_token,omitempty"`
	Extensions         json.RawMessage `json:"extensions,omitempty"`
}

type gitConfigFile struct {
	PullStrategy *string `json:"pull_strategy,omitempty"`
}

// appearanceConfigFile is the on-disk mirror of AppearanceConfig. Every field is
// omitempty and the block as a whole is written only when a field is set, so an
// untouched install gains no "appearance" key.
type appearanceConfigFile struct {
	ColorTheme         string   `json:"color_theme,omitempty"`
	IconTheme          string   `json:"icon_theme,omitempty"`
	ExtraExtensionDirs []string `json:"extra_extension_dirs,omitempty"`
}

type ocodeConfigFile struct {
	Compact                    compactConfigFile           `json:"compact"`
	Advisor                    advisorConfigFile           `json:"advisor"`
	Git                        *gitConfigFile              `json:"git,omitempty"`
	Permissions                permissionConfigFile        `json:"permissions"`
	Plugins                    pluginsConfigFile           `json:"plugins"`
	Browser                    browserConfigFile           `json:"browser"`
	TTS                        TTSConfig                   `json:"tts,omitempty"`
	STT                        STTConfig                   `json:"stt,omitempty"`
	UpstashBox                 UpstashBoxConfig            `json:"upstash_box,omitempty"`
	ChatVerbosity              *chatVerbosityConfigFile    `json:"chat_verbosity,omitempty"`
	Appearance                 *appearanceConfigFile       `json:"appearance,omitempty"`
	QuickActions               *QuickActionsConfig         `json:"quick_actions,omitempty"`
	ExternalPlugins            map[string]PluginConfig     `json:"external_plugins,omitempty"`
	LocalModels                map[string]LocalModelConfig `json:"local_models,omitempty"`
	LocalAPI                   *LocalAPIConfig             `json:"local_api,omitempty"`
	DB                         DBConfig                    `json:"db"`
	Security                   securityConfigFile          `json:"security"`
	Discovery                  discoveryConfigFile         `json:"discovery"`
	Skills                     *skillsConfigFile           `json:"skills,omitempty"`
	DocSearch                  docSearchConfigFile         `json:"doc_search"`
	Search                     searchConfigFile            `json:"search"`
	NetworkGuard               networkGuardConfigFile      `json:"network_guard"`
	ContentGuard               contentGuardConfigFile      `json:"content_guard"`
	Goal                       goalConfigFile              `json:"goal"`
	AdvisorGate                advisorGateConfigFile       `json:"advisor_gate"`
	BrowserRun                 browserRunConfigFile        `json:"browser_run"`
	LoopStuck                  loopStuckConfigFile         `json:"loop_stuck"`
	MemoryEnabled              *bool                       `json:"memory_enabled,omitempty"`
	DocPromptEnabled           *bool                       `json:"doc_prompt_enabled,omitempty"`
	SuggestedResponsesEnabled  *bool                       `json:"suggested_responses_enabled,omitempty"`
	CommunicationStyleEnabled  *bool                       `json:"communication_style_enabled,omitempty"`
	PreferenceMemoryEnabled    *bool                       `json:"preference_memory_enabled,omitempty"`
	AutoShareOnStart           *bool                       `json:"auto_share_on_start,omitempty"`
	MCPAccessEnabled           *bool                       `json:"mcp_access_enabled,omitempty"`
	MCPCloudEnabled            *bool                       `json:"mcp_cloud_enabled,omitempty"`
	MCPLogRetentionDays        *int                        `json:"mcp_log_retention_days,omitempty"`
	ProfileDebug               *bool                       `json:"profile_debug,omitempty"`
	TerminalScrollbackLines    *int                        `json:"terminal_scrollback_lines,omitempty"`
	TerminalFontFamily         string                      `json:"terminal_font_family,omitempty"`
	TerminalFontSize           *int                        `json:"terminal_font_size,omitempty"`
	TerminalShell              string                      `json:"terminal_shell,omitempty"`
	TerminalAppearanceSource   string                      `json:"terminal_appearance_source,omitempty"`
	TerminalCellWidthPercent   *float64                    `json:"terminal_cell_width_percent,omitempty"`
	TerminalCellHeightPercent  *float64                    `json:"terminal_cell_height_percent,omitempty"`
	TerminalTheme              string                      `json:"terminal_theme,omitempty"`
	ExtraAllowedPaths          []string                    `json:"extra_allowed_paths,omitempty"`
	Editor                     string                      `json:"editor,omitempty"`
	EditorMode                 string                      `json:"editor_mode,omitempty"`
	IDEMode                    string                      `json:"ide_mode,omitempty"`
	SmallModel                 string                      `json:"small_model,omitempty"`
	SmallModelEnabled          *bool                       `json:"small_model_enabled,omitempty"`
	RecapModel                 string                      `json:"recap_model,omitempty"`
	RecapModelEnabled          *bool                       `json:"recap_model_enabled,omitempty"`
	ExplorerModel              string                      `json:"explorer_model,omitempty"`
	ExplorerModelEnabled       *bool                       `json:"explorer_model_enabled,omitempty"`
	ContextModel               string                      `json:"context_model,omitempty"`
	ContextModelEnabled        *bool                       `json:"context_model_enabled,omitempty"`
	SpeechSummaryModel         string                      `json:"speech_summary_model,omitempty"`
	SpeechSummaryEnabled       *bool                       `json:"speech_summary_enabled,omitempty"`
	AutoContinueEnabled        *bool                       `json:"auto_continue_enabled,omitempty"`
	AutoContinueModel          string                      `json:"auto_continue_model,omitempty"`
	PulseModel                 string                      `json:"pulse_model,omitempty"`
	PulseSystemPrompt          string                      `json:"pulse_system_prompt,omitempty"`
	Prompts                    map[string]PromptOverride   `json:"prompts,omitempty"`
	PulseActivationModel       string                      `json:"pulse_activation_model,omitempty"`
	PulseAutoReceive           *bool                       `json:"pulse_auto_receive,omitempty"`
	PulseAutoGapMs             *int                        `json:"pulse_auto_gap_ms,omitempty"`
	PulseAutoCompact           *bool                       `json:"pulse_auto_compact,omitempty"`
	PulseCompactTokenThreshold *int                        `json:"pulse_compact_token_threshold,omitempty"`
	PulseCompactPctThreshold   *int                        `json:"pulse_compact_pct_threshold,omitempty"`
	RecapTimeoutSeconds        *int                        `json:"recap_timeout_seconds,omitempty"`
	UndoMaxAgeDelta            *int                        `json:"undo_max_age_delta,omitempty"`
	MaxConcurrentAgents        *int                        `json:"max_concurrent_agents,omitempty"`
	CommitMsgModel             string                      `json:"commit_msg_model,omitempty"`
	CommitMsgPrompt            string                      `json:"commit_msg_prompt,omitempty"`
	TUI                        tuiConfigFile               `json:"tui"`
	MaxSteps                   int                         `json:"max_steps,omitempty"`
	LoopStuckThresholdMinutes  *int                        `json:"loop_stuck_threshold_minutes,omitempty"`
	MaxImageDim                int                         `json:"image_max_dim,omitempty"`
	UploadDir                  string                      `json:"upload_dir,omitempty"`
	BackendURL                 string                      `json:"backend_url,omitempty"`
	SyncURL                    string                      `json:"sync_url,omitempty"`
	FakeAgent                  string                      `json:"fake_agent,omitempty"`
	KakiitBaseURL              string                      `json:"kakiit_base_url,omitempty"`
	Ocr                        *ocr.OcrConfig              `json:"ocr,omitempty"`
	ImageGen                   *ImageGenConfig             `json:"imagegen,omitempty"`
	VideoGen                   *VideoGenConfig             `json:"videogen,omitempty"`
	AudioGen                   *AudioGenConfig             `json:"audiogen,omitempty"`
	ComputerUse                *ComputerUseConfig          `json:"computer_use,omitempty"`
	SystemPermissions          *sysperm.Config             `json:"system_permissions,omitempty"`
	Profiles                   map[string]ProfileDelta     `json:"profiles,omitempty"`
	// Legacy fields (read from old configs for migration)
	OcrModel   string `json:"ocr_model,omitempty"`
	OcrEnabled *bool  `json:"ocr_enabled,omitempty"`
}

func defaultCompactConfig() CompactConfig {
	return CompactConfig{
		Enabled:                         true,
		TokenThreshold:                  0.80,
		MaxInputTokens:                  400000,
		KeepRecentTurns:                 3,
		MinMessages:                     8,
		SummaryTimeoutSeconds:           600,
		SummaryFirstTokenTimeoutSeconds: 300,
		SummaryMaxRetries:               1,
		MaxSummaryInputTokens:           50000,
	}
}

func defaultTUIConfig() TUIConfig {
	mouseDefault := true
	sidebarDefault := true
	return TUIConfig{
		Mouse:         &mouseDefault,
		Scroll:        3.0,
		LeaderTimeout: 2000,
		ShowSidebar:   &sidebarDefault,
	}
}

func defaultSecurityConfig() SecurityConfig {
	return SecurityConfig{
		Redaction: RedactionConfig{
			Enabled:          false,
			Model:            "",
			FailMode:         "block",
			Mode:             "",
			AllowRemoteTier2: false,
			SkipLLMIfClean:   nil,
		},
	}
}

func defaultOcodeConfig() OcodeConfig {
	return OcodeConfig{
		Compact:                   defaultCompactConfig(),
		Advisor:                   defaultAdvisorConfig(),
		Git:                       defaultGitConfig(),
		Permissions:               defaultPermissionConfig(),
		Browser:                   BrowserConfig{IdleTimeoutMinutes: 10, ScreencastQuality: DefaultScreencastQuality, HTREnabled: true, HTRRemoteAutoStart: true, HTRPort: 3846, HTRNativeHostName: "com.ocode.htrcontrol", HTRShared: true, NoSandbox: true, RemoteDebugging: true},
		TTS:                       TTSConfig{Engine: "browser-native", Mode: "manual"},
		ChatVerbosity:             defaultChatVerbosityConfig(),
		QuickActions:              SeedQuickActions(),
		MemoryEnabled:             true,
		SuggestedResponsesEnabled: true,
		CommunicationStyleEnabled: true,
		MCPAccessEnabled:          true,
		MCPLogRetentionDays:       DefaultMCPLogRetentionDays,
		PreferenceMemoryEnabled:   false,
		SmallModelEnabled:         true,
		RecapModelEnabled:         false,
		ExplorerModelEnabled:      false,
		ContextModelEnabled:       false,
		// Summarising before speech is the DEFAULT experience (listen instead of
		// reading a wall of code); every sibling gate above defaults false.
		SpeechSummaryEnabled:      true,
		Security:                  defaultSecurityConfig(),
		Discovery:                 defaultDiscoveryConfig(),
		DocSearch:                 defaultJudgeModelConfig(),
		Search:                    defaultJudgeModelConfig(),
		NetworkGuard:              defaultJudgeModelConfig(),
		ContentGuard:              defaultJudgeModelConfig(),
		Goal:                      defaultJudgeModelConfig(),
		AdvisorGate:               defaultJudgeModelConfig(),
		BrowserRun:                defaultJudgeModelConfig(),
		LoopStuck:                 defaultJudgeModelConfig(),
		LoopStuckThresholdMinutes: DefaultLoopStuckThresholdMinutes,
		RecapTimeoutSeconds:       120,
		UndoMaxAgeDelta:           10,
		MaxConcurrentAgents:       2,
		FakeAgent:                 DefaultFakeAgent,
		LocalAPI:                  defaultLocalAPIConfig(),
		TerminalScrollbackLines:   DefaultTerminalScrollbackLines,
		TerminalAppearanceSource:  DefaultTerminalAppearanceSource,
		TUI:                       defaultTUIConfig(),
		Ocr:                       ocr.DefaultOcrConfig(),
		Extra:                     make(map[string]json.RawMessage),
		ImageGen:                  DefaultImageGenConfig(),
		VideoGen:                  DefaultVideoGenConfig(),
		AudioGen:                  DefaultAudioGenConfig(),
		ComputerUse:               DefaultComputerUseConfig(),
		SystemPermissions:         sysperm.DefaultConfig(),
	}
}

func defaultDiscoveryConfig() DiscoveryConfig {
	return DiscoveryConfig{
		Enabled:          false,
		EmbeddingModel:   "",
		EmbeddingBackend: "local",
		LocalModelStatus: "none",
		PinnedSkills:     []string{"brainstorming", "using-superpowers"},
		IgnorePaths:      DefaultDiscoveryIgnorePaths(),
		JudgeModel:       defaultJudgeModel,
	}
}

// DefaultDiscoveryIgnorePaths returns the built-in discovery ignore list.
// Callers receive a copy and may mutate it freely.
func DefaultDiscoveryIgnorePaths() []string {
	return []string{
		"skills/",
		".opencode/",
		".claude/",
		".qwen/",
		".agent/",
		".pnpm/",
		"node_modules/",
		"vendor/",
		".git/",
		"dist/",
		"build/",
		"target/",
	}
}

func defaultAdvisorConfig() AdvisorConfig {
	return AdvisorConfig{
		Enabled:  true,
		Provider: "deepseek",
		Model:    "deepseek-v4-pro",
		// "done" verifies completion claims, gated by the advisor_gate judge.
		// Set "checkpoints": [] in ocode.json to disable.
		Checkpoints: []string{"done"},
	}
}

func defaultPermissionConfig() PermissionConfig {
	return PermissionConfig{
		Mode: "normal",
		Tools: map[string]string{
			"read":            "allow",
			"glob":            "allow",
			"grep":            "allow",
			"rgrep":           "allow",
			"sqlite_schema":   "allow",
			"sqlite_query":    "allow",
			"sqlite_exec":     "ask",
			"list":            "allow",
			"lsp":             "allow",
			"ast":             "allow",
			"write":           "allow",
			"edit":            "allow",
			"multi_edit":      "allow",
			"multiedit":       "allow",
			"multi_file_edit": "allow",
			"replace_lines":   "allow",
			"apply_patch":     "allow",
			"delete":          "ask",
			"format":          "allow",
			"bash":            "ask",
			"webfetch":        "ask",
			"websearch":       "ask",
			"chat_send":       "ask",
			"agent":           "ask",
			"task":            "ask",
			"skill":           "allow",
			"question":        "allow",
			"ui_render":       "allow",
			"ui_ask":          "allow",
		},
		Bash: BashPermissionConfig{Prefixes: map[string]string{}, AutoAllowPrefixes: []string{}, PrefixModes: map[string]string{}},
		Auto: &AutoPermissionConfig{
			Enabled:                  false,
			Model:                    "",
			AllowDestructive:         false,
			Prompt:                   "",
			MaxContextBytes:          4096,
			MaxContextSources:        2,
			MaxContextLinesPerSource: 80,
			MinConfidence:            0.80,
			Grants:                   nil,
		},
	}
}

func LoadOcodeConfig(cfg *Config) error {
	ocode := defaultOcodeConfig()

	globalPath, err := getGlobalOcodeConfigPath()
	if err == nil {
		if err := loadOcodeConfigFile(globalPath, &ocode); err != nil {
			return fmt.Errorf("load global ocode config: %w", err)
		}
	}

	// Extra allowed paths are per project: only the project settings file
	// contributes. The global ocodeconfig.json key is legacy and intentionally
	// ignored so one project's grant never widens every other project.
	if settingsPath := getProjectSettingsPath(); settingsPath != "" {
		extraPaths, pErr := loadProjectSettings(settingsPath)
		if pErr != nil {
			return fmt.Errorf("load project settings: %w", pErr)
		}
		if len(extraPaths) > 0 {
			ocode.ExtraAllowedPaths = extraPaths
		}
	}

	if ocode.EditorMode == "" {
		if os.Getenv("TMUX") != "" {
			ocode.EditorMode = EditorModeTmuxSplit
		} else {
			ocode.EditorMode = EditorModeExternal
		}
	}

	// External plugins (source/dir/ref/enabled packages like "orchestrator")
	// are owned by ocodeconfig.json, not opencode.json — cfg.Plugins is
	// populated exclusively from here (see loadFromFile in config.go, which
	// intentionally skips opencode.json's "plugins" key).
	cfg.Plugins = ocode.ExternalPlugins
	if cfg.Plugins == nil {
		cfg.Plugins = make(map[string]PluginConfig)
	}

	// Seed the process-wide prompt override store from the same load that fills
	// cfg.Ocode, so a fresh process and a config reload both see the file.
	SetPromptOverrides(ocode.Prompts)
	cfg.Ocode = ocode
	return nil
}

// loadProjectSettings loads extra_allowed_paths from .ocode/settings.json.
// Returns an empty slice if the file does not exist.
// Uses map[string]json.RawMessage to preserve unknown fields.
func loadProjectSettings(path string) ([]string, error) {
	if path == "" {
		return []string{}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil // File doesn't exist, not an error
		}
		return nil, fmt.Errorf("read project settings: %w", err)
	}

	// Decode into generic map to preserve unknown keys
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse project settings: %w", err)
	}

	// Extract extra_allowed_paths if present
	var paths []string
	if pathsRaw, ok := raw["extra_allowed_paths"]; ok {
		if err := json.Unmarshal(pathsRaw, &paths); err != nil {
			return nil, fmt.Errorf("parse extra_allowed_paths: %w", err)
		}
	}

	return paths, nil
}

// saveProjectSettings persists extra_allowed_paths to .ocode/settings.json.
// Uses key-preserving merge (map[string]json.RawMessage) to avoid data loss.
// Creates .ocode directory and file if they don't exist.
func saveProjectSettings(path string, paths []string) error {
	if path == "" {
		return fmt.Errorf("empty path")
	}

	// Ensure .ocode directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("create .ocode directory: %w", err)
	}

	// Load existing file (if it exists) to preserve unknown fields
	var raw map[string]json.RawMessage
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &raw); err != nil {
			return fmt.Errorf("parse existing settings: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read settings file: %w", err)
	} else {
		raw = make(map[string]json.RawMessage)
	}

	// Update only extra_allowed_paths
	pathsData, err := json.Marshal(paths)
	if err != nil {
		return fmt.Errorf("marshal paths: %w", err)
	}
	raw["extra_allowed_paths"] = pathsData

	// Write back
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write settings file: %w", err)
	}

	return nil
}

func loadOcodeConfigFile(path string, cfg *OcodeConfig) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	cleanData := stripJSONCComments(data)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(cleanData, &raw); err != nil {
		return fmt.Errorf("parse ocodeconfig %s: %w", path, err)
	}

	var file ocodeConfigFile
	if err := json.Unmarshal(cleanData, &file); err != nil {
		return fmt.Errorf("decode ocodeconfig %s: %w", path, err)
	}

	if _, ok := raw["compact"]; ok {
		applyCompactConfig(&cfg.Compact, file.Compact)
		delete(raw, "compact")
	}

	if _, ok := raw["advisor"]; ok {
		applyAdvisorConfig(&cfg.Advisor, file.Advisor)
		delete(raw, "advisor")
	}

	if _, ok := raw["git"]; ok {
		if err := applyGitConfig(&cfg.Git, file.Git); err != nil {
			return err
		}
		delete(raw, "git")
	}

	if _, ok := raw["permissions"]; ok {
		applyPermissionConfig(&cfg.Permissions, file.Permissions)
		delete(raw, "permissions")
	}

	if _, ok := raw["plugins"]; ok {
		if file.Plugins.AST != nil {
			cfg.Plugins.AST = *file.Plugins.AST
		}
		delete(raw, "plugins")
	}

	if _, ok := raw["external_plugins"]; ok {
		if cfg.ExternalPlugins == nil {
			cfg.ExternalPlugins = make(map[string]PluginConfig, len(file.ExternalPlugins))
		}
		for name, p := range file.ExternalPlugins {
			cfg.ExternalPlugins[name] = p
		}
		delete(raw, "external_plugins")
	}

	if _, ok := raw["local_models"]; ok {
		if cfg.LocalModels == nil {
			cfg.LocalModels = make(map[string]LocalModelConfig, len(file.LocalModels))
		}
		for id, lm := range file.LocalModels {
			cfg.LocalModels[id] = lm
		}
		delete(raw, "local_models")
	}

	if _, ok := raw["local_api"]; ok {
		if file.LocalAPI != nil {
			cfg.LocalAPI = file.LocalAPI.withDefaults()
		}
		delete(raw, "local_api")
	}

	if _, ok := raw["db"]; ok {
		cfg.DB = file.DB
		delete(raw, "db")
	}

	if _, ok := raw["security"]; ok {
		if err := applySecurityConfig(&cfg.Security, file.Security); err != nil {
			return err
		}
		delete(raw, "security")
	}

	if _, ok := raw["discovery"]; ok {
		applyDiscoveryConfig(&cfg.Discovery, file.Discovery)
		delete(raw, "discovery")
	}

	if _, ok := raw["skills"]; ok {
		applySkillsConfig(&cfg.Skills, file.Skills)
		delete(raw, "skills")
	}

	if _, ok := raw["doc_search"]; ok {
		applyJudgeModelConfig(&cfg.DocSearch.JudgeModel, file.DocSearch.JudgeModel)
		delete(raw, "doc_search")
	}
	if _, ok := raw["search"]; ok {
		applyJudgeModelConfig(&cfg.Search.JudgeModel, file.Search.JudgeModel)
		delete(raw, "search")
	}
	if _, ok := raw["network_guard"]; ok {
		applyJudgeModelConfig(&cfg.NetworkGuard.JudgeModel, file.NetworkGuard.JudgeModel)
		delete(raw, "network_guard")
	}
	if _, ok := raw["content_guard"]; ok {
		applyJudgeModelConfig(&cfg.ContentGuard.JudgeModel, file.ContentGuard.JudgeModel)
		delete(raw, "content_guard")
	}
	if _, ok := raw["goal"]; ok {
		applyJudgeModelConfig(&cfg.Goal.JudgeModel, file.Goal.JudgeModel)
		delete(raw, "goal")
	}
	if _, ok := raw["advisor_gate"]; ok {
		applyJudgeModelConfig(&cfg.AdvisorGate.JudgeModel, file.AdvisorGate.JudgeModel)
		delete(raw, "advisor_gate")
	}
	if _, ok := raw["browser_run"]; ok {
		applyJudgeModelConfig(&cfg.BrowserRun.JudgeModel, file.BrowserRun.JudgeModel)
		delete(raw, "browser_run")
	}

	if _, ok := raw["loop_stuck"]; ok {
		applyJudgeModelConfig(&cfg.LoopStuck.JudgeModel, file.LoopStuck.JudgeModel)
		delete(raw, "loop_stuck")
	}

	if _, ok := raw["browser"]; ok {
		if err := applyBrowserConfig(&cfg.Browser, file.Browser); err != nil {
			return fmt.Errorf("browser: %w", err)
		}
		delete(raw, "browser")
	}

	if _, ok := raw["tts"]; ok {
		if file.TTS.Engine != "" {
			cfg.TTS.Engine = file.TTS.Engine
		}
		if file.TTS.Voice != "" {
			cfg.TTS.Voice = file.TTS.Voice
		}
		if file.TTS.Mode != "" {
			cfg.TTS.Mode = file.TTS.Mode
		}
		if len(file.TTS.ModelVoice) > 0 {
			cfg.TTS.ModelVoice = make(map[string]string, len(file.TTS.ModelVoice))
			for k, v := range file.TTS.ModelVoice {
				cfg.TTS.ModelVoice[k] = v
			}
		}
		delete(raw, "tts")
	}

	if _, ok := raw["stt"]; ok {
		cfg.STT = file.STT
		delete(raw, "stt")
	}

	if _, ok := raw["upstash_box"]; ok {
		cfg.UpstashBox = file.UpstashBox
		cfg.UpstashBox.normalize()
		delete(raw, "upstash_box")
	}

	if _, ok := raw["chat_verbosity"]; ok {
		if err := applyChatVerbosityConfig(&cfg.ChatVerbosity, file.ChatVerbosity); err != nil {
			return fmt.Errorf("chat_verbosity: %w", err)
		}
		delete(raw, "chat_verbosity")
	}

	if _, ok := raw["appearance"]; ok {
		cfg.Appearance = appearanceFromFile(file.Appearance)
		delete(raw, "appearance")
	}

	if _, ok := raw["quick_actions"]; ok {
		if file.QuickActions != nil {
			cfg.QuickActions = NormalizeQuickActions(*file.QuickActions)
			// Validate on load, exactly as chat_verbosity does above. Normalize
			// alone would let a hand-edited strip (too many chips, duplicate ids,
			// a retired icon) load silently, and writeOcodeConfigFile would then
			// write that same invalid block straight back -- an invalid strip
			// that perpetuates itself, and a cap Task 3's PUT depends on that an
			// editor can walk straight past. Failing the whole load is the
			// deliberate cost: it is what the chat_verbosity precedent already
			// does, and a loud error beats a silently broken strip.
			if err := cfg.QuickActions.Validate(); err != nil {
				return fmt.Errorf("quick_actions: %w", err)
			}
			// Branch on Chips == nil, never on len(Chips) == 0. The type's doc
			// makes nil the "absent" marker for both a missing key and a JSON
			// null, while a non-nil empty slice is the user having deleted
			// every chip. A length check would resurrect the starters for them.
			if cfg.QuickActions.Chips == nil {
				cfg.QuickActions = SeedQuickActions()
			}
		} else {
			cfg.QuickActions = SeedQuickActions()
		}
		delete(raw, "quick_actions")
	} else {
		// An absent key seeds the starters WITHOUT the loader writing a default
		// to disk, so a fresh install still renders today's three pills.
		// defaultOcodeConfig already seeded; restating it here binds the
		// contract to the loader and covers a caller that passes a zero-value
		// OcodeConfig.
		cfg.QuickActions = SeedQuickActions()
	}

	// extra_allowed_paths is per project (.ocode/settings.json); the global key
	// is legacy and ignored on load so it cannot apply to every project.
	delete(raw, "extra_allowed_paths")

	if _, ok := raw["editor"]; ok {
		if file.Editor != "" {
			cfg.Editor = file.Editor
		}
		delete(raw, "editor")
	}

	if _, ok := raw["editor_mode"]; ok {
		if file.EditorMode != "" {
			cfg.EditorMode = file.EditorMode
		}
		delete(raw, "editor_mode")
	}

	if _, ok := raw["ide_mode"]; ok {
		if file.IDEMode != "" {
			cfg.IDEMode = file.IDEMode
		}
		delete(raw, "ide_mode")
	}

	if _, ok := raw["small_model"]; ok {
		if file.SmallModel != "" {
			cfg.SmallModel = file.SmallModel
		}
		delete(raw, "small_model")
	}
	if _, ok := raw["small_model_enabled"]; ok {
		if file.SmallModelEnabled != nil {
			cfg.SmallModelEnabled = *file.SmallModelEnabled
		}
		delete(raw, "small_model_enabled")
	}

	if _, ok := raw["recap_model"]; ok {
		if file.RecapModel != "" {
			cfg.RecapModel = file.RecapModel
		}
		delete(raw, "recap_model")
	}
	if _, ok := raw["recap_model_enabled"]; ok {
		if file.RecapModelEnabled != nil {
			cfg.RecapModelEnabled = *file.RecapModelEnabled
		}
		delete(raw, "recap_model_enabled")
	}

	if _, ok := raw["explorer_model"]; ok {
		if file.ExplorerModel != "" {
			cfg.ExplorerModel = file.ExplorerModel
		}
		delete(raw, "explorer_model")
	}
	if _, ok := raw["explorer_model_enabled"]; ok {
		if file.ExplorerModelEnabled != nil {
			cfg.ExplorerModelEnabled = *file.ExplorerModelEnabled
		}
		delete(raw, "explorer_model_enabled")
	}

	if _, ok := raw["context_model"]; ok {
		if file.ContextModel != "" {
			cfg.ContextModel = file.ContextModel
		}
		delete(raw, "context_model")
	}
	if _, ok := raw["context_model_enabled"]; ok {
		if file.ContextModelEnabled != nil {
			cfg.ContextModelEnabled = *file.ContextModelEnabled
		}
		delete(raw, "context_model_enabled")
	}

	if _, ok := raw["speech_summary_model"]; ok {
		if file.SpeechSummaryModel != "" {
			cfg.SpeechSummaryModel = file.SpeechSummaryModel
		}
		delete(raw, "speech_summary_model")
	}
	// Guarded on PRESENCE, not on the value: the default is true, so an explicit
	// `"speech_summary_enabled": false` in the file must win, while an ABSENT key
	// leaves the default standing.
	if _, ok := raw["speech_summary_enabled"]; ok {
		if file.SpeechSummaryEnabled != nil {
			cfg.SpeechSummaryEnabled = *file.SpeechSummaryEnabled
		}
		delete(raw, "speech_summary_enabled")
	}

	if _, ok := raw["auto_continue_enabled"]; ok {
		if file.AutoContinueEnabled != nil {
			cfg.AutoContinueEnabled = *file.AutoContinueEnabled
		}
		delete(raw, "auto_continue_enabled")
	}
	if _, ok := raw["auto_continue_model"]; ok {
		if file.AutoContinueModel != "" {
			cfg.AutoContinueModel = file.AutoContinueModel
		}
		delete(raw, "auto_continue_model")
	}
	if _, ok := raw["pulse_model"]; ok {
		if file.PulseModel != "" {
			cfg.PulseModel = file.PulseModel
		}
		delete(raw, "pulse_model")
	}
	if _, ok := raw["pulse_system_prompt"]; ok {
		if file.PulseSystemPrompt != "" {
			cfg.PulseSystemPrompt = file.PulseSystemPrompt
		}
		delete(raw, "pulse_system_prompt")
	}
	if _, ok := raw["prompts"]; ok {
		cfg.Prompts = file.Prompts
		delete(raw, "prompts")
	}
	if _, ok := raw["pulse_activation_model"]; ok {
		if file.PulseActivationModel != "" {
			cfg.PulseActivationModel = file.PulseActivationModel
		}
		delete(raw, "pulse_activation_model")
	}
	if _, ok := raw["pulse_auto_receive"]; ok {
		if file.PulseAutoReceive != nil {
			cfg.PulseAutoReceive = *file.PulseAutoReceive
		}
		delete(raw, "pulse_auto_receive")
	}
	if _, ok := raw["pulse_auto_gap_ms"]; ok {
		if file.PulseAutoGapMs != nil {
			cfg.PulseAutoGapMs = *file.PulseAutoGapMs
		}
		delete(raw, "pulse_auto_gap_ms")
	}
	if _, ok := raw["pulse_auto_compact"]; ok {
		if file.PulseAutoCompact != nil {
			cfg.PulseAutoCompact = *file.PulseAutoCompact
		}
		delete(raw, "pulse_auto_compact")
	}
	if _, ok := raw["pulse_compact_token_threshold"]; ok {
		if file.PulseCompactTokenThreshold != nil {
			cfg.PulseCompactTokenThreshold = *file.PulseCompactTokenThreshold
		}
		delete(raw, "pulse_compact_token_threshold")
	}
	if _, ok := raw["pulse_compact_pct_threshold"]; ok {
		if file.PulseCompactPctThreshold != nil {
			cfg.PulseCompactPctThreshold = *file.PulseCompactPctThreshold
		}
		delete(raw, "pulse_compact_pct_threshold")
	}

	if _, ok := raw["commit_msg_model"]; ok {
		if file.CommitMsgModel != "" {
			cfg.CommitMsgModel = file.CommitMsgModel
		}
		delete(raw, "commit_msg_model")
	}

	if _, ok := raw["commit_msg_prompt"]; ok {
		if file.CommitMsgPrompt != "" {
			cfg.CommitMsgPrompt = file.CommitMsgPrompt
		}
		delete(raw, "commit_msg_prompt")
	}

	if _, ok := raw["recap_timeout_seconds"]; ok {
		if file.RecapTimeoutSeconds != nil {
			cfg.RecapTimeoutSeconds = *file.RecapTimeoutSeconds
		}
		delete(raw, "recap_timeout_seconds")
	}

	if _, ok := raw["undo_max_age_delta"]; ok {
		if file.UndoMaxAgeDelta != nil && *file.UndoMaxAgeDelta > 0 {
			cfg.UndoMaxAgeDelta = *file.UndoMaxAgeDelta
		}
		delete(raw, "undo_max_age_delta")
	}

	if _, ok := raw["max_concurrent_agents"]; ok {
		// Unlike most int settings, 0 is a valid explicit value here (means
		// unlimited), so apply whenever the key is present rather than
		// gating on > 0.
		if file.MaxConcurrentAgents != nil {
			cfg.MaxConcurrentAgents = *file.MaxConcurrentAgents
		}
		delete(raw, "max_concurrent_agents")
	}

	if _, ok := raw["memory_enabled"]; ok {
		if file.MemoryEnabled != nil {
			cfg.MemoryEnabled = *file.MemoryEnabled
		}
		delete(raw, "memory_enabled")
	}

	if _, ok := raw["terminal_scrollback_lines"]; ok {
		if file.TerminalScrollbackLines != nil {
			cfg.TerminalScrollbackLines = NormalizeTerminalScrollbackLines(*file.TerminalScrollbackLines)
		}
		delete(raw, "terminal_scrollback_lines")
	}

	if _, ok := raw["terminal_font_family"]; ok {
		cfg.TerminalFontFamily = file.TerminalFontFamily
		delete(raw, "terminal_font_family")
	}

	if _, ok := raw["terminal_font_size"]; ok {
		if file.TerminalFontSize != nil {
			cfg.TerminalFontSize = NormalizeTerminalFontSize(*file.TerminalFontSize)
		}
		delete(raw, "terminal_font_size")
	}

	if _, ok := raw["terminal_shell"]; ok {
		cfg.TerminalShell = file.TerminalShell
		delete(raw, "terminal_shell")
	}

	if _, ok := raw["terminal_appearance_source"]; ok {
		cfg.TerminalAppearanceSource = NormalizeTerminalAppearanceSource(file.TerminalAppearanceSource)
		delete(raw, "terminal_appearance_source")
	}

	if _, ok := raw["terminal_cell_width_percent"]; ok {
		if file.TerminalCellWidthPercent != nil {
			cfg.TerminalCellWidthPercent = NormalizeTerminalCellWidthPercent(*file.TerminalCellWidthPercent)
		}
		// Deleted whenever present, including an explicit null: leaving it in raw
		// sends it to Extra, where the merge below writes it back over the
		// canonical value.
		delete(raw, "terminal_cell_width_percent")
	}

	if _, ok := raw["terminal_cell_height_percent"]; ok {
		if file.TerminalCellHeightPercent != nil {
			cfg.TerminalCellHeightPercent = NormalizeTerminalCellHeightPercent(*file.TerminalCellHeightPercent)
		}
		delete(raw, "terminal_cell_height_percent")
	}

	if _, ok := raw["terminal_theme"]; ok {
		cfg.TerminalTheme = strings.TrimSpace(file.TerminalTheme)
		delete(raw, "terminal_theme")
	}

	if _, ok := raw["doc_prompt_enabled"]; ok {
		if file.DocPromptEnabled != nil {
			cfg.DocPromptEnabled = *file.DocPromptEnabled
		}
		delete(raw, "doc_prompt_enabled")
	}

	if _, ok := raw["suggested_responses_enabled"]; ok {
		if file.SuggestedResponsesEnabled != nil {
			cfg.SuggestedResponsesEnabled = *file.SuggestedResponsesEnabled
		}
		delete(raw, "suggested_responses_enabled")
	}

	if _, ok := raw["communication_style_enabled"]; ok {
		if file.CommunicationStyleEnabled != nil {
			cfg.CommunicationStyleEnabled = *file.CommunicationStyleEnabled
		}
		delete(raw, "communication_style_enabled")
	}

	if _, ok := raw["mcp_access_enabled"]; ok {
		if file.MCPAccessEnabled != nil {
			cfg.MCPAccessEnabled = *file.MCPAccessEnabled
		}
		delete(raw, "mcp_access_enabled")
	}

	if _, ok := raw["mcp_cloud_enabled"]; ok {
		if file.MCPCloudEnabled != nil {
			cfg.MCPCloudEnabled = *file.MCPCloudEnabled
		}
		delete(raw, "mcp_cloud_enabled")
	}

	if _, ok := raw["mcp_log_retention_days"]; ok {
		if file.MCPLogRetentionDays != nil {
			cfg.MCPLogRetentionDays = normalizeMCPLogRetentionDays(*file.MCPLogRetentionDays)
		}
		delete(raw, "mcp_log_retention_days")
	}

	if _, ok := raw["preference_memory_enabled"]; ok {
		if file.PreferenceMemoryEnabled != nil {
			cfg.PreferenceMemoryEnabled = *file.PreferenceMemoryEnabled
		}
		delete(raw, "preference_memory_enabled")
	}

	if _, ok := raw["auto_share_on_start"]; ok {
		if file.AutoShareOnStart != nil {
			cfg.AutoShareOnStart = *file.AutoShareOnStart
		}
		delete(raw, "auto_share_on_start")
	}

	if _, ok := raw["profile_debug"]; ok {
		if file.ProfileDebug != nil {
			cfg.ProfileDebug = *file.ProfileDebug
		}
		delete(raw, "profile_debug")
	}

	if _, ok := raw["tui"]; ok {
		applyTUIConfig(&cfg.TUI, file.TUI)
		delete(raw, "tui")
	}

	if _, ok := raw["max_steps"]; ok {
		if file.MaxSteps > 0 {
			cfg.MaxSteps = file.MaxSteps
		}
		delete(raw, "max_steps")
	}

	if _, ok := raw["loop_stuck_threshold_minutes"]; ok {
		// A pointer, because 0 is a valid explicit value here (detector off)
		// while an absent key must keep the default. Negative normalizes back
		// to the default so a hand-edited file cannot silently disable checks
		// with a typo.
		if file.LoopStuckThresholdMinutes != nil {
			v := *file.LoopStuckThresholdMinutes
			if v < 0 {
				v = DefaultLoopStuckThresholdMinutes
			}
			cfg.LoopStuckThresholdMinutes = v
		}
		delete(raw, "loop_stuck_threshold_minutes")
	}

	if _, ok := raw["image_max_dim"]; ok {
		if file.MaxImageDim > 0 {
			cfg.MaxImageDim = file.MaxImageDim
		}
		delete(raw, "image_max_dim")
	}

	if _, ok := raw["upload_dir"]; ok {
		cfg.UploadDir = file.UploadDir
		delete(raw, "upload_dir")
	}

	if _, ok := raw["backend_url"]; ok {
		if normalized, err := NormalizeBackendURL(file.BackendURL); err == nil {
			cfg.BackendURL = normalized
			delete(raw, "backend_url")
		} else {
			// Normalization failed: leave the raw json.RawMessage in `raw`
			// so it flows through to cfg.Extra and a later save round-trips
			// it intact instead of silently dropping the user's value.
			// Surface the failure via log for field diagnosis.
			log.Printf("config: invalid backend_url %q on disk, preserving raw value: %v", file.BackendURL, err)
		}
	}

	if _, ok := raw["sync_url"]; ok {
		if normalized, err := NormalizeSyncURL(file.SyncURL); err == nil {
			cfg.SyncURL = normalized
			delete(raw, "sync_url")
		} else {
			// Leave raw in place so the next save round-trips it.
			log.Printf("config: invalid sync_url %q on disk, preserving raw value: %v", file.SyncURL, err)
		}
	}

	if _, ok := raw["fake_agent"]; ok {
		if normalized, err := NormalizeFakeAgent(file.FakeAgent); err == nil {
			cfg.FakeAgent = normalized
			delete(raw, "fake_agent")
		} else {
			log.Printf("config: invalid fake_agent %q on disk, preserving raw value: %v", file.FakeAgent, err)
		}
	}

	// kakiit_base_url is a plain URL string (no normalization beyond trimming
	// whitespace): unlike backend_url/sync_url it targets a developer-controlled
	// LLM gateway root that may legitimately be http://<lan-host>:<port>.
	if _, ok := raw["kakiit_base_url"]; ok {
		cfg.KakiitBaseURL = strings.TrimSpace(file.KakiitBaseURL)
		delete(raw, "kakiit_base_url")
	}

	if rawOcr, ok := raw["ocr"]; ok && rawOcr != nil {
		var ocrCfg ocr.OcrConfig
		if data, err := json.Marshal(rawOcr); err == nil {
			if json.Unmarshal(data, &ocrCfg) == nil {
				cfg.Ocr = ocrCfg
			}
		}
		delete(raw, "ocr")
	} else {
		// Legacy migration: ocr_model + ocr_enabled
		if _, ok := raw["ocr_model"]; ok {
			if file.Ocr != nil {
				cfg.Ocr.OpenAI.Model = file.Ocr.OpenAI.Model
			} else if file.OcrModel != "" {
				cfg.Ocr.OpenAI.Model = file.OcrModel
			}
			delete(raw, "ocr_model")
		}
		if _, ok := raw["ocr_enabled"]; ok {
			if file.Ocr != nil {
				cfg.Ocr.Enabled = file.Ocr.Enabled
			} else if file.OcrEnabled != nil {
				cfg.Ocr.Enabled = *file.OcrEnabled
			}
			delete(raw, "ocr_enabled")
		}
	}

	if rawImg, ok := raw["imagegen"]; ok && rawImg != nil {
		var imgCfg ImageGenConfig
		if data, err := json.Marshal(rawImg); err == nil {
			if json.Unmarshal(data, &imgCfg) == nil {
				cfg.ImageGen = imgCfg
			}
		}
		delete(raw, "imagegen")
	}

	if rawVid, ok := raw["videogen"]; ok && rawVid != nil {
		var vidCfg VideoGenConfig
		if data, err := json.Marshal(rawVid); err == nil {
			if json.Unmarshal(data, &vidCfg) == nil {
				cfg.VideoGen = vidCfg
			}
		}
		delete(raw, "videogen")
	}

	if rawAud, ok := raw["audiogen"]; ok && rawAud != nil {
		var audCfg AudioGenConfig
		if data, err := json.Marshal(rawAud); err == nil {
			if json.Unmarshal(data, &audCfg) == nil {
				cfg.AudioGen = audCfg
			}
		}
		delete(raw, "audiogen")
	}

	if rawCU, ok := raw["computer_use"]; ok && rawCU != nil {
		var cuCfg ComputerUseConfig
		if data, err := json.Marshal(rawCU); err == nil {
			if json.Unmarshal(data, &cuCfg) == nil {
				cfg.ComputerUse = cuCfg
			}
		}
		delete(raw, "computer_use")
	}

	if rawSP, ok := raw["system_permissions"]; ok && rawSP != nil {
		var spCfg sysperm.Config
		if err := json.Unmarshal(rawSP, &spCfg); err != nil {
			log.Printf("config: invalid system_permissions in %s, keeping defaults: %v", path, err)
		} else {
			if spCfg.Entries == nil {
				spCfg.Entries = map[string]sysperm.EntryConfig{}
			}
			cfg.SystemPermissions = spCfg
		}
		delete(raw, "system_permissions")
	}

	if _, ok := raw["profiles"]; ok {
		if len(file.Profiles) > 0 {
			if cfg.Profiles == nil {
				cfg.Profiles = make(map[string]ProfileDelta, len(file.Profiles))
			}
			for name, delta := range file.Profiles {
				if err := ValidateProfileName(name); err != nil {
					continue
				}
				cfg.Profiles[name] = delta
			}
		} else {
			// Preserve empty map if explicitly set to {} to distinguish from absent.
			if rawProfiles, err := json.Marshal(raw["profiles"]); err == nil && string(rawProfiles) == "{}" {
				if cfg.Profiles == nil {
					cfg.Profiles = make(map[string]ProfileDelta)
				}
			}
		}
		delete(raw, "profiles")
	}

	if cfg.Extra == nil {
		cfg.Extra = make(map[string]json.RawMessage)
	}
	for k, v := range raw {
		cfg.Extra[k] = v
	}

	// Repair the "db" section from the separate template map. The map is
	// the copy that survives: it is kept verbatim by an ocode binary that
	// predates the env_template field, while the in-section field is not.
	// A connection whose template was stripped by such a binary is restored
	// from the map here, but only when it carries no URL and no template of its
	// own, and the entry's fingerprint matches it (a pre-fingerprint bare-string
	// entry applies on those guards alone; the next save fingerprints it).
	templates, err := dbEnvTemplates(cfg.Extra)
	if err != nil {
		log.Printf("config: ignoring malformed db connection templates on disk, keeping the raw value: %v", err)
	}
	reconcileDBEnvTemplates(cfg.DB.Connections, templates)
	envFiles, err := dbEnvFiles(cfg.Extra)
	if err != nil {
		log.Printf("config: ignoring malformed db connection env files on disk, keeping the raw value: %v", err)
	}
	reconcileDBEnvFiles(cfg.DB.Connections, envFiles)

	return nil
}

func applyPermissionConfig(dst *PermissionConfig, src permissionConfigFile) {
	if src.Mode != "" {
		dst.Mode = src.Mode
	}
	if dst.Tools == nil {
		dst.Tools = make(map[string]string)
	}
	for k, v := range src.Tools {
		dst.Tools[k] = v
	}
	if dst.Bash.Prefixes == nil {
		dst.Bash.Prefixes = make(map[string]string)
	}
	for k, v := range src.Bash.Prefixes {
		dst.Bash.Prefixes[k] = v
	}
	dst.Bash.AutoAllowPrefixes = append([]string(nil), src.Bash.AutoAllowPrefixes...)
	// Replace, not merge: the saver writes the full list, so a stale host
	// left over from an earlier save must not survive a shorter one.
	dst.AllowedHosts = append([]string(nil), src.AllowedHosts...)
	dst.ContentGuard = src.ContentGuard.Clone()
	if dst.Bash.PrefixModes == nil {
		dst.Bash.PrefixModes = make(map[string]string)
	}
	for k, v := range src.Bash.PrefixModes {
		dst.Bash.PrefixModes[k] = v
	}
	// Auto block: when present in src, merge field-by-field so unset fields
	// keep their default values (e.g. MaxContextBytes: 4096). A nil src.Auto
	// means the user did not set the block in the file, so we leave the
	// destination's defaults intact.
	if src.Auto != nil {
		applyAutoPermissionConfig(dst.Auto, src.Auto)
	}
}

// applyGitConfig merges the on-disk git block into the in-memory default. An
// absent block or an absent field keeps the current value, so a partial write
// from an older binary cannot reset the strategy; an unknown value is rejected.
func applyGitConfig(dst *GitConfig, src *gitConfigFile) error {
	if src == nil || src.PullStrategy == nil {
		return nil
	}
	next := dst.withDefaults()
	next.PullStrategy = strings.TrimSpace(*src.PullStrategy)
	if err := next.Validate(); err != nil {
		return err
	}
	*dst = next
	return nil
}

// appearanceFromFile converts the on-disk block into the in-memory one. An
// absent block or an absent field reads as the zero value (no theme selected,
// no extra roots), which is what an untouched install should get.
//
// Nothing here is validated: a theme id is resolved against the discovered
// extension set by the server, and spec §13 requires an unknown value to degrade
// to a warning and a fallback rather than to fail the load.
func appearanceFromFile(src *appearanceConfigFile) AppearanceConfig {
	if src == nil {
		return AppearanceConfig{}
	}
	return NormalizeAppearanceConfig(AppearanceConfig{
		ColorTheme:         src.ColorTheme,
		IconTheme:          src.IconTheme,
		ExtraExtensionDirs: src.ExtraExtensionDirs,
	})
}

// NormalizeAppearanceConfig trims the theme ids, drops empty and duplicate
// extra roots, and keeps the declared order. It is idempotent, so a caller can
// apply it before validating a settings request.
func NormalizeAppearanceConfig(cfg AppearanceConfig) AppearanceConfig {
	cfg.ColorTheme = strings.TrimSpace(cfg.ColorTheme)
	cfg.IconTheme = strings.TrimSpace(cfg.IconTheme)
	if len(cfg.ExtraExtensionDirs) == 0 {
		cfg.ExtraExtensionDirs = nil
		return cfg
	}
	seen := make(map[string]struct{}, len(cfg.ExtraExtensionDirs))
	dirs := make([]string, 0, len(cfg.ExtraExtensionDirs))
	for _, dir := range cfg.ExtraExtensionDirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		if _, ok := seen[dir]; ok {
			continue
		}
		seen[dir] = struct{}{}
		dirs = append(dirs, dir)
	}
	if len(dirs) == 0 {
		dirs = nil
	}
	cfg.ExtraExtensionDirs = dirs
	return cfg
}

// IsZero reports whether the block carries no selection at all. The writer uses
// it to leave "appearance" off disk for an untouched install, so a later change
// to a default can still reach an existing config.
func (c AppearanceConfig) IsZero() bool {
	return c.ColorTheme == "" && c.IconTheme == "" && len(c.ExtraExtensionDirs) == 0
}

func applyChatVerbosityConfig(dst *ChatVerbosityConfig, src *chatVerbosityConfigFile) error {
	if src == nil {
		return nil
	}
	next := dst.withDefaults()
	if src.Preset != nil {
		if !validChatVerbosityPreset(*src.Preset) {
			return fmt.Errorf("chat_verbosity.preset must be one of %q, %q, or %q", ChatVerbosityFull, ChatVerbosityBalanced, ChatVerbosityQuiet)
		}
		next.Preset = *src.Preset
	}
	if src.Overrides != nil {
		for name, value := range *src.Overrides {
			dst := chatVerbosityOverrideField(&next.Overrides, name)
			if dst == nil {
				return fmt.Errorf("chat_verbosity.overrides: unknown override category: %s", name)
			}
			if value == nil || !chatOverrideAllowed(name, *value) {
				return fmt.Errorf("chat_verbosity.overrides.%s must be one of %s", name, chatOverrideChoices(name))
			}
			*dst = *value
		}
	}
	if err := next.Validate(); err != nil {
		return err
	}
	*dst = next
	return nil
}

func applyAutoPermissionConfig(dst *AutoPermissionConfig, src *autoPermissionConfigFile) {
	if dst == nil {
		return
	}
	if src == nil {
		return
	}
	if src.Enabled != nil {
		dst.Enabled = *src.Enabled
	}
	if src.Model != nil {
		dst.Model = *src.Model
	}
	if src.AllowDestructive != nil {
		dst.AllowDestructive = *src.AllowDestructive
	}
	if src.Prompt != nil {
		dst.Prompt = *src.Prompt
	}
	if src.MaxContextBytes != nil {
		dst.MaxContextBytes = *src.MaxContextBytes
	}
	if src.MaxContextSources != nil {
		dst.MaxContextSources = *src.MaxContextSources
	}
	if src.MaxContextLinesPerSource != nil {
		dst.MaxContextLinesPerSource = *src.MaxContextLinesPerSource
	}
	if src.MinConfidence != nil {
		dst.MinConfidence = *src.MinConfidence
	}
	if src.Grants != nil {
		// Replace (not append) — Grants is the persisted auto-grant list as
		// derived by Go; the file is a complete snapshot of that list.
		dst.Grants = append([]AutoGrant(nil), src.Grants...)
	}
	if src.RelaxedConcerns != nil {
		// Replace (not append) — the file is a complete snapshot of the
		// user's opt-outs, so unticking a box must not merge with the old set.
		dst.RelaxedConcerns = append([]string(nil), src.RelaxedConcerns...)
	}
}

func applySecurityConfig(dst *SecurityConfig, src securityConfigFile) error {
	if src.Redaction.Enabled != nil {
		dst.Redaction.Enabled = *src.Redaction.Enabled
	}
	if src.Redaction.Model != nil {
		dst.Redaction.Model = *src.Redaction.Model
	}
	if src.Redaction.BaseURL != nil {
		dst.Redaction.BaseURL = *src.Redaction.BaseURL
	}
	if src.Redaction.FailMode != nil {
		dst.Redaction.FailMode = *src.Redaction.FailMode
	}
	if src.Redaction.Mode != nil {
		dst.Redaction.Mode = *src.Redaction.Mode
	}
	if src.Redaction.AllowRemoteTier2 != nil {
		dst.Redaction.AllowRemoteTier2 = *src.Redaction.AllowRemoteTier2
	}
	if src.Redaction.SkipLLMIfClean != nil {
		dst.Redaction.SkipLLMIfClean = src.Redaction.SkipLLMIfClean
	}
	if src.Redaction.CustomWords != nil {
		dst.Redaction.CustomWords = append([]string(nil), src.Redaction.CustomWords...)
	}
	if src.Redaction.PIICategories != nil {
		dst.Redaction.PIICategories = append([]string(nil), src.Redaction.PIICategories...)
	}
	return ValidatePIICategories(dst.Redaction.PIICategories)
}

func applyTUIConfig(dst *TUIConfig, src tuiConfigFile) {
	if src.Theme != "" {
		dst.Theme = src.Theme
	}
	if src.Mouse != nil {
		dst.Mouse = src.Mouse
	}
	if src.Scroll != 0 {
		dst.Scroll = src.Scroll
	}
	if src.LeaderTimeout != 0 {
		dst.LeaderTimeout = src.LeaderTimeout
	}
	if src.Branchless != nil {
		dst.Branchless = *src.Branchless
	}
	if src.ShowSidebar != nil {
		dst.ShowSidebar = src.ShowSidebar
	}
	if dst.Keybinds == nil {
		dst.Keybinds = make(map[string]string)
	}
	for k, v := range src.Keybinds {
		dst.Keybinds[k] = v
	}
}

func applyAdvisorConfig(dst *AdvisorConfig, src advisorConfigFile) {
	if src.Provider != "" {
		dst.Provider = src.Provider
	}
	if src.Model != "" {
		dst.Model = src.Model
	}
	if src.Enabled != nil {
		dst.Enabled = *src.Enabled
	}
	if src.ClaudeCode != nil {
		dst.ClaudeCode = *src.ClaudeCode
	}
	// nil = key absent, keep default; [] = explicitly disable all checkpoints.
	if src.Checkpoints != nil {
		dst.Checkpoints = src.Checkpoints
	}
}

func applyCompactConfig(dst *CompactConfig, src compactConfigFile) {
	if src.Enabled != nil {
		dst.Enabled = *src.Enabled
	}
	if src.SummaryProvider != nil {
		dst.SummaryProvider = *src.SummaryProvider
	}
	if src.SummaryModel != nil {
		dst.SummaryModel = *src.SummaryModel
	}
	if src.TokenThreshold != nil {
		dst.TokenThreshold = *src.TokenThreshold
	}
	if src.MaxInputTokens != nil {
		dst.MaxInputTokens = *src.MaxInputTokens
	}
	if src.KeepRecentTurns != nil {
		dst.KeepRecentTurns = *src.KeepRecentTurns
	}
	if src.KeepRecentTokens != nil {
		dst.KeepRecentTokens = *src.KeepRecentTokens
	}
	if src.MinMessages != nil {
		dst.MinMessages = *src.MinMessages
	}
	if src.SummaryTimeoutSeconds != nil {
		dst.SummaryTimeoutSeconds = *src.SummaryTimeoutSeconds
	}
	if src.SummaryFirstTokenTimeoutSeconds != nil {
		dst.SummaryFirstTokenTimeoutSeconds = *src.SummaryFirstTokenTimeoutSeconds
	}
	if src.SummaryMaxRetries != nil {
		dst.SummaryMaxRetries = *src.SummaryMaxRetries
	}
	if src.MaxSummaryInputTokens != nil {
		dst.MaxSummaryInputTokens = *src.MaxSummaryInputTokens
	}
}

func applyDiscoveryConfig(dst *DiscoveryConfig, src discoveryConfigFile) {
	if src.Enabled != nil {
		dst.Enabled = *src.Enabled
	}
	if src.EmbeddingModel != "" {
		dst.EmbeddingModel = src.EmbeddingModel
	}
	if src.EmbeddingBackend != "" {
		dst.EmbeddingBackend = src.EmbeddingBackend
	}
	if src.LocalModelStatus != "" {
		dst.LocalModelStatus = src.LocalModelStatus
	}
	if src.LocalServerURL != "" {
		dst.LocalServerURL = src.LocalServerURL
	}
	if src.PinnedSkills != nil {
		dst.PinnedSkills = append([]string{}, src.PinnedSkills...)
	}
	if src.IgnorePaths != nil {
		dst.IgnorePaths = mergeDiscoveryIgnorePaths(DefaultDiscoveryIgnorePaths(), src.IgnorePaths)
	}
	applyJudgeModelConfig(&dst.JudgeModel, src.JudgeModel)
}

func applyBrowserConfig(dst *BrowserConfig, src browserConfigFile) error {
	if len(src.Extensions) != 0 {
		return fmt.Errorf("browser.extensions is not supported yet")
	}
	if src.ChromePath != "" {
		dst.ChromePath = src.ChromePath
	}
	if src.IdleTimeoutMinutes != nil {
		if *src.IdleTimeoutMinutes < 0 {
			return fmt.Errorf("browser.idle_timeout_minutes must be >= 0, got %d", *src.IdleTimeoutMinutes)
		}
		// Explicit 0 keeps the default (10) in dst — it does not mean "reap
		// immediately".
		if *src.IdleTimeoutMinutes > 0 {
			dst.IdleTimeoutMinutes = *src.IdleTimeoutMinutes
		}
	}
	if src.ScreencastQuality != nil {
		if *src.ScreencastQuality < 0 || *src.ScreencastQuality > 100 {
			return fmt.Errorf("browser.screencast_quality must be 1-100, got %d", *src.ScreencastQuality)
		}
		// Explicit 0 keeps the default in dst — it does not mean "worst quality".
		if *src.ScreencastQuality > 0 {
			dst.ScreencastQuality = *src.ScreencastQuality
		}
	}
	if src.HTREnabled != nil {
		dst.HTREnabled = *src.HTREnabled
	}
	if src.HTRRemoteAutoStart != nil {
		dst.HTRRemoteAutoStart = *src.HTRRemoteAutoStart
	}
	if src.HTRExtensionPath != "" {
		dst.HTRExtensionPath = src.HTRExtensionPath
	}
	if src.HTRCliPath != "" {
		dst.HTRCliPath = src.HTRCliPath
	}
	if src.HTRPort != nil {
		if *src.HTRPort < 0 || *src.HTRPort > 65535 {
			return fmt.Errorf("browser.htr_port must be 0-65535, got %d", *src.HTRPort)
		}
		dst.HTRPort = *src.HTRPort
	}
	if src.HTRSocketPath != "" {
		dst.HTRSocketPath = src.HTRSocketPath
	}
	if src.HTRNativeHostName != "" {
		if !validHTRNativeHostName(src.HTRNativeHostName) {
			return fmt.Errorf("browser.htr_native_host_name must use the com.ocode.* namespace")
		}
		dst.HTRNativeHostName = src.HTRNativeHostName
	}
	if src.HTRShared != nil {
		dst.HTRShared = *src.HTRShared
	}
	if src.HTRToken != "" {
		dst.HTRToken = src.HTRToken
	}
	return nil
}

func mergeDiscoveryIgnorePaths(base, extra []string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	add := func(paths []string) {
		for _, p := range paths {
			if p == "" {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	add(base)
	add(extra)
	return out
}

func SaveOcodeConfig(cfg *OcodeConfig) error {
	_, err := saveOcodeConfigChanged(cfg)
	return err
}

// saveOcodeConfigChanged is SaveOcodeConfig that also reports whether the file
// content changed. Every OnConfigSaved.Fire() site needs that answer: an
// identical save writes nothing and must not wake the listeners.
func saveOcodeConfigChanged(cfg *OcodeConfig) (bool, error) {
	path, err := ActiveOcodeConfigPath()
	if err != nil {
		return false, err
	}
	return writeOcodeConfigFileChanged(path, cfg)
}

// STTConfig is the persisted speech-to-text selection. Model is a catalog id
// from internal/stt; empty means the default model.
type STTConfig struct {
	Model string `json:"model,omitempty"`
	// RemoveFillers controls the post-transcription cleanup of hesitation
	// sounds. It is a pointer so an absent key means the default (on): a plain
	// bool would read as "off" on every install written before the setting
	// existed, and the user would see no cleanup after upgrading.
	RemoveFillers *bool `json:"remove_fillers,omitempty"`
}

// FillerCleanupEnabled reports whether transcripts should have hesitation
// sounds removed. An unset setting means on.
func (c STTConfig) FillerCleanupEnabled() bool {
	return c.RemoveFillers == nil || *c.RemoveFillers
}

// SaveOcodeSTTConfig replaces the persisted speech-to-text settings (model and
// filler-word cleanup) while preserving the other ocode configuration
// sections. Replacing the whole struct means every caller must start from
// LoadOcodeConfigCopy and change only its own field, or it drops the other.
func SaveOcodeSTTConfig(stt STTConfig) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.STT = stt
		return nil
	})
}

// SaveOcodeTTSConfig updates only the persisted speech selection while
// preserving the other ocode configuration sections.
func SaveOcodeTTSConfig(tts TTSConfig) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TTS = tts
		return nil
	})
}

// SaveOcodeWallpaperConfig updates only the persisted wallpaper config
// while preserving the other ocode configuration sections.
func SaveOcodeWallpaperConfig(cfg wallpaper.WallpaperConfig) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Wallpaper = cfg
		return nil
	})
}

// lockOcodeConfig acquires a cross-process advisory lock on ocodeconfig.json
// via an exclusive-create lock file, so a read-modify-write from one ocode
// session can't interleave with another's and silently drop its change.
// Returns an unlock func; on timeout it gives up waiting and returns a no-op
// unlock rather than hanging the caller indefinitely.
func lockOcodeConfig() (func(), error) {
	path, err := ActiveOcodeConfigPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	return lockFilePath(path + ".lock")
}

// lockFilePath is the shared advisory-lock primitive: an exclusive-create lock
// file with a bounded wait, used by both the global config and each project's
// .ocode/settings.json (their lock files live in different directories, so they
// never contend with each other).
func lockFilePath(lockPath string) (func(), error) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			f.Close()
			return func() { os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		// A crashed process can leave the lock file behind forever; steal it
		// once it's clearly stale rather than deadlocking every future save.
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return func() {}, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// withOcodeConfigLock loads the current config under lockOcodeConfig, lets fn
// mutate it, and writes it back before releasing — the standard shape for
// every Save* setter below. This closes the load-modify-write race that a
// OnConfigSaved is invoked after every successful ocodeconfig.json file
// write. Clients register callbacks with OnConfigSaved.Add; the zero value
// is ready to use. Used by internal/sync to debounce background push.
var OnConfigSaved hook.Hooks

// bare loadFullOcodeConfig()+SaveOcodeConfig() pair leaves open between two
// concurrent ocode sessions.
func withOcodeConfigLock(fn func(cfg *OcodeConfig) error) error {
	unlock, err := lockOcodeConfig()
	if err != nil {
		return err
	}
	defer unlock()
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return fmt.Errorf("load ocode config: %w", err)
	}
	if err := fn(cfg); err != nil {
		return err
	}
	changed, err := saveOcodeConfigChanged(cfg)
	if err != nil {
		return err
	}
	if changed {
		OnConfigSaved.Fire()
	}
	return nil
}

// writeOcodeConfigFile is writeOcodeConfigFileChanged for callers that do not
// need to know whether the file changed.
func writeOcodeConfigFile(path string, cfg *OcodeConfig) error {
	_, err := writeOcodeConfigFileChanged(path, cfg)
	return err
}

// writeOcodeConfigFileChanged writes cfg to path, unless the serialized bytes
// already equal the file's bytes. It reports whether it wrote. An identical
// save skips the snapshot backup and the rename, so mtime does not move and
// no OnConfigSaved listener is woken for a no-op.
func writeOcodeConfigFileChanged(path string, cfg *OcodeConfig) (bool, error) {
	if cfg == nil {
		d := defaultOcodeConfig()
		cfg = &d
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return false, err
	}

	discoveryMap := map[string]interface{}{
		"enabled":            cfg.Discovery.Enabled,
		"embedding_model":    cfg.Discovery.EmbeddingModel,
		"embedding_backend":  cfg.Discovery.EmbeddingBackend,
		"local_model_status": cfg.Discovery.LocalModelStatus,
		"pinned_skills":      cfg.Discovery.PinnedSkills,
		"ignore_paths":       cfg.Discovery.IgnorePaths,
	}
	// local_server_url is opt-in: empty stays the default (use the bundled
	// server), a non-empty value is persisted so a user pointing at LM
	// Studio (or a custom llama-server) doesn't have to re-set it on every
	// run.
	if cfg.Discovery.LocalServerURL != "" {
		discoveryMap["local_server_url"] = cfg.Discovery.LocalServerURL
	}
	chatVerbosity := cfg.ChatVerbosity.withDefaults()
	payload := map[string]interface{}{
		"compact":        cfg.Compact,
		"advisor":        cfg.Advisor,
		"permissions":    cfg.Permissions,
		"security":       cfg.Security,
		"discovery":      discoveryMap,
		"browser":        cfg.Browser,
		"tts":            cfg.TTS,
		"stt":            cfg.STT,
		"chat_verbosity": chatVerbosity,
		"quick_actions":  NormalizeQuickActions(cfg.QuickActions),
	}
	// Only written when the user has selected something, so an untouched install
	// gains no key and a later change to the fallback can still apply.
	if appearance := NormalizeAppearanceConfig(cfg.Appearance); !appearance.IsZero() {
		payload["appearance"] = appearance
	}
	// Only written once the user departs from the rebase default, so an
	// untouched install gains no new key and a switch back to rebase removes it.
	if gitCfg := cfg.Git.withDefaults(); gitCfg.PullStrategy != GitPullStrategyRebase {
		payload["git"] = gitCfg
	}
	if cfg.Plugins.AST {
		payload["plugins"] = cfg.Plugins
	}
	// Only written when at least one list is non-empty, so an untouched install
	// gains no new key. `Skills` itself marshals as {"disabled","enabled"}.
	if len(cfg.Skills.Disabled) > 0 || len(cfg.Skills.Enabled) > 0 {
		payload["skills"] = cfg.Skills
	}
	if len(cfg.ExternalPlugins) > 0 {
		payload["external_plugins"] = cfg.ExternalPlugins
	}
	if len(cfg.LocalModels) > 0 {
		payload["local_models"] = cfg.LocalModels
	}
	// Written only once the gateway is enabled or a value differs from its
	// default, so an untouched install gains no key.
	if cfg.LocalAPI.Enabled || cfg.LocalAPI.Port != LocalAPIDefaultPort || cfg.LocalAPI.MaxLoaded != LocalAPIDefaultMaxLoaded {
		payload["local_api"] = cfg.LocalAPI
	}
	// Written only once an account, a non-default backend or a login-state
	// assignment exists, so an untouched install gains no key.
	if len(cfg.UpstashBox.Accounts) > 0 || cfg.UpstashBox.Backend() != UpstashBoxBackendLocal || len(cfg.UpstashBox.LoginStates) > 0 {
		payload["upstash_box"] = cfg.UpstashBox
	}
	if len(cfg.DB.Connections) > 0 {
		payload["db"] = cfg.DB
	}
	// The environment templates are ALSO written under their own top-level
	// key, which an ocode binary that predates the env_template field does
	// not recognise and therefore writes back verbatim. Without this copy, a
	// save from such a binary would silently destroy the user's
	// environment-backed connection.
	//
	// This assignment happens AFTER the Extra loop below, so the canonical
	// value always wins over a stale copy in Extra.
	dbEnvTemplatesCanonical := dbConnectionTemplates(cfg.DB.Connections)
	// Same forward-compatibility story for a connection's selected dotenv
	// file: a binary that predates env_file cannot see it in the db section.
	dbEnvFilesCanonical := dbConnectionEnvFiles(cfg.DB.Connections)
	if len(cfg.ExtraAllowedPaths) > 0 {
		seen := make(map[string]struct{}, len(cfg.ExtraAllowedPaths))
		deduped := cfg.ExtraAllowedPaths[:0:0]
		for _, p := range cfg.ExtraAllowedPaths {
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				deduped = append(deduped, p)
			}
		}
		payload["extra_allowed_paths"] = deduped
	}
	if cfg.Editor != "" {
		payload["editor"] = cfg.Editor
	}
	if cfg.EditorMode != "" && cfg.EditorMode != EditorModeExternal {
		payload["editor_mode"] = cfg.EditorMode
	}
	if cfg.IDEMode != "" {
		payload["ide_mode"] = cfg.IDEMode
	}
	if cfg.SmallModel != "" {
		payload["small_model"] = cfg.SmallModel
	}
	payload["small_model_enabled"] = cfg.SmallModelEnabled
	if cfg.RecapModel != "" {
		payload["recap_model"] = cfg.RecapModel
	}
	payload["recap_model_enabled"] = cfg.RecapModelEnabled
	if cfg.ExplorerModel != "" {
		payload["explorer_model"] = cfg.ExplorerModel
	}
	payload["explorer_model_enabled"] = cfg.ExplorerModelEnabled
	if cfg.ContextModel != "" {
		payload["context_model"] = cfg.ContextModel
	}
	if cfg.SpeechSummaryModel != "" {
		payload["speech_summary_model"] = cfg.SpeechSummaryModel
	}
	payload["speech_summary_enabled"] = cfg.SpeechSummaryEnabled
	payload["context_model_enabled"] = cfg.ContextModelEnabled
	payload["auto_continue_enabled"] = cfg.AutoContinueEnabled
	if cfg.AutoContinueModel != "" {
		payload["auto_continue_model"] = cfg.AutoContinueModel
	}
	if cfg.PulseModel != "" {
		payload["pulse_model"] = cfg.PulseModel
	}
	if cfg.PulseSystemPrompt != "" {
		payload["pulse_system_prompt"] = cfg.PulseSystemPrompt
	}
	if len(cfg.Prompts) > 0 {
		payload["prompts"] = cfg.Prompts
	}
	if cfg.PulseActivationModel != "" {
		payload["pulse_activation_model"] = cfg.PulseActivationModel
	}
	if cfg.PulseAutoReceive {
		payload["pulse_auto_receive"] = true
	}
	if cfg.PulseAutoGapMs > 0 {
		payload["pulse_auto_gap_ms"] = cfg.PulseAutoGapMs
	}
	if cfg.PulseAutoCompact {
		payload["pulse_auto_compact"] = true
	}
	if cfg.PulseCompactTokenThreshold > 0 {
		payload["pulse_compact_token_threshold"] = cfg.PulseCompactTokenThreshold
	}
	if cfg.PulseCompactPctThreshold > 0 {
		payload["pulse_compact_pct_threshold"] = cfg.PulseCompactPctThreshold
	}
	if cfg.RecapTimeoutSeconds > 0 {
		payload["recap_timeout_seconds"] = cfg.RecapTimeoutSeconds
	}
	if cfg.CommitMsgModel != "" {
		payload["commit_msg_model"] = cfg.CommitMsgModel
	}
	if cfg.CommitMsgPrompt != "" {
		payload["commit_msg_prompt"] = cfg.CommitMsgPrompt
	}
	payload["memory_enabled"] = cfg.MemoryEnabled
	payload["doc_prompt_enabled"] = cfg.DocPromptEnabled
	payload["suggested_responses_enabled"] = cfg.SuggestedResponsesEnabled
	payload["communication_style_enabled"] = cfg.CommunicationStyleEnabled
	payload["preference_memory_enabled"] = cfg.PreferenceMemoryEnabled
	payload["auto_share_on_start"] = cfg.AutoShareOnStart
	payload["mcp_access_enabled"] = cfg.MCPAccessEnabled
	payload["mcp_cloud_enabled"] = cfg.MCPCloudEnabled
	payload["mcp_log_retention_days"] = normalizeMCPLogRetentionDays(cfg.MCPLogRetentionDays)
	payload["profile_debug"] = cfg.ProfileDebug
	payload["terminal_scrollback_lines"] = NormalizeTerminalScrollbackLines(cfg.TerminalScrollbackLines)
	if cfg.TerminalFontFamily != "" {
		payload["terminal_font_family"] = cfg.TerminalFontFamily
	}
	if cfg.TerminalFontSize > 0 {
		payload["terminal_font_size"] = NormalizeTerminalFontSize(cfg.TerminalFontSize)
	}
	if cfg.TerminalShell != "" {
		payload["terminal_shell"] = cfg.TerminalShell
	}
	// Appearance keys are written only when they differ from their defaults. A
	// default on disk would pin it, so a later change to the default could never
	// reach an existing install. The savers store a default percentage as 0, so
	// an explicit 100/110 and an untouched config produce the same file.
	if src := NormalizeTerminalAppearanceSource(cfg.TerminalAppearanceSource); src != DefaultTerminalAppearanceSource {
		payload["terminal_appearance_source"] = src
	}
	if cfg.TerminalCellWidthPercent != 0 {
		payload["terminal_cell_width_percent"] = NormalizeTerminalCellWidthPercent(cfg.TerminalCellWidthPercent)
	}
	if cfg.TerminalCellHeightPercent != 0 {
		payload["terminal_cell_height_percent"] = NormalizeTerminalCellHeightPercent(cfg.TerminalCellHeightPercent)
	}
	if cfg.TerminalTheme != "" {
		payload["terminal_theme"] = cfg.TerminalTheme
	}
	if cfg.MaxSteps > 0 {
		payload["max_steps"] = cfg.MaxSteps
	}
	if cfg.MaxImageDim > 0 {
		payload["image_max_dim"] = cfg.MaxImageDim
	}
	if cfg.UndoMaxAgeDelta > 0 {
		payload["undo_max_age_delta"] = cfg.UndoMaxAgeDelta
	}
	// Always written (unlike the other max_* settings): 0 is a meaningful
	// explicit value (unlimited), not "unset", so it must round-trip.
	payload["max_concurrent_agents"] = cfg.MaxConcurrentAgents
	if cfg.UploadDir != "" {
		payload["upload_dir"] = cfg.UploadDir
	}
	if len(cfg.Profiles) > 0 {
		payload["profiles"] = cfg.Profiles
	}
	payload["ocr"] = cfg.Ocr
	payload["imagegen"] = cfg.ImageGen
	payload["videogen"] = cfg.VideoGen
	payload["audiogen"] = cfg.AudioGen
	payload["computer_use"] = cfg.ComputerUse
	payload["system_permissions"] = cfg.SystemPermissions
	if cfg.TUI.Theme != "" || cfg.TUI.Mouse != nil || cfg.TUI.Scroll != 0 || cfg.TUI.LeaderTimeout != 0 || len(cfg.TUI.Keybinds) > 0 {
		payload["tui"] = cfg.TUI
	}
	for k, v := range cfg.Extra {
		// Canonical keys are set either by the Extra loop (preserving raw
		// on-disk values that failed normalization) or overridden afterward
		// by the canonical setters below when a valid normalized value exists.
		if k == "compact" || k == "advisor" || k == "permissions" || k == "plugins" || k == "external_plugins" || k == "local_models" || k == "local_api" || k == "db" || k == "extra_allowed_paths" || k == "max_steps" || k == "discovery" || k == "recap_model" || k == "recap_model_enabled" || k == "auto_continue_enabled" || k == "auto_continue_model" || k == "ocr" || k == "terminal_enabled" || k == "terminal_scrollback_lines" || k == "terminal_font_family" || k == "terminal_font_size" || k == "terminal_shell" || k == "terminal_appearance_source" || k == "terminal_cell_width_percent" || k == "terminal_cell_height_percent" || k == "terminal_theme" || k == "profiles" || k == "profile_debug" || k == "system_permissions" || k == "chat_verbosity" || k == "appearance" || k == "quick_actions" || k == "prompts" || k == "git" || k == "mcp_access_enabled" || k == "mcp_cloud_enabled" || k == "mcp_log_retention_days" {
			continue
		}
		payload[k] = v
	}
	// The canonical template map wins over a stale copy in Extra (which the
	// loop above just wrote). Written after the loop, on purpose.
	if len(dbEnvTemplatesCanonical) > 0 {
		raw, err := json.Marshal(dbEnvTemplatesCanonical)
		if err != nil {
			return false, fmt.Errorf("marshal %s: %w", DBEnvTemplatesKey, err)
		}
		payload[DBEnvTemplatesKey] = json.RawMessage(raw)
	} else if _, err := dbEnvTemplates(cfg.Extra); err != nil {
		// The stored map is unreadable, so it cannot be proven stale. Keep it
		// verbatim (the Extra loop above already wrote it) rather than delete
		// it on a parse failure.
		log.Printf("config: keeping unreadable db connection templates on save: %v", err)
	} else {
		// No template connections left: drop the key so a stale map cannot
		// resurrect one.
		delete(payload, DBEnvTemplatesKey)
	}
	// Written after the Extra loop so the canonical map wins over a stale
	// copy preserved from disk.
	if len(dbEnvFilesCanonical) > 0 {
		raw, err := json.Marshal(dbEnvFilesCanonical)
		if err != nil {
			return false, fmt.Errorf("marshal %s: %w", DBEnvFilesKey, err)
		}
		payload[DBEnvFilesKey] = json.RawMessage(raw)
	} else if _, err := dbEnvFiles(cfg.Extra); err != nil {
		log.Printf("config: keeping unreadable db connection env files on save: %v", err)
	} else {
		delete(payload, DBEnvFilesKey)
	}
	// Canonical backend_url/sync_url setters run AFTER the Extra loop so a
	// valid normalized value always wins over a preserved raw value from
	// Extra; when empty (normalization failed), the Extra value passes
	// through and round-trips intact.
	if cfg.BackendURL != "" {
		payload["backend_url"] = cfg.BackendURL
	}
	if cfg.SyncURL != "" {
		payload["sync_url"] = cfg.SyncURL
	}
	if cfg.FakeAgent != "" {
		payload["fake_agent"] = cfg.FakeAgent
	}
	if cfg.KakiitBaseURL != "" {
		payload["kakiit_base_url"] = cfg.KakiitBaseURL
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return false, err
	}
	data = append(data, '\n')
	// Identical bytes: nothing to write. Skipping the backup and the rename keeps
	// mtime still, and the caller skips OnConfigSaved. Only the mode is fixed up,
	// because the rename used to leave it at 0644 on every save; chmod changes
	// neither content nor mtime.
	if existing, rerr := os.ReadFile(path); rerr == nil && bytes.Equal(existing, data) {
		return false, correctOcodeConfigMode(path)
	}
	if err := snapshot.Backup(path); err != nil {
		return false, fmt.Errorf("backup ocode config: %w", err)
	}
	// Atomic write: a crash mid-write must not truncate the live config (every
	// saver re-reads this file, so a corrupt write would cascade to defaults).
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return false, fmt.Errorf("write ocode config tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return false, fmt.Errorf("rename ocode config: %w", err)
	}
	return true, nil
}

// correctOcodeConfigMode sets ocodeconfig.json to 0644, the mode every rewrite
// has always produced. It is the only thing an identical save touches.
func correctOcodeConfigMode(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm() == 0o644 {
		return nil
	}
	if err := os.Chmod(path, 0o644); err != nil {
		return fmt.Errorf("chmod ocode config: %w", err)
	}
	return nil
}

// Profile CRUD — all use withOcodeConfigLock so concurrent sessions cannot drop each other's changes.

func SaveProfile(name string, delta ProfileDelta) error {
	if err := ValidateProfileName(name); err != nil {
		return err
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Profiles == nil {
			cfg.Profiles = make(map[string]ProfileDelta)
		}
		cfg.Profiles[name] = delta
		return nil
	})
}

// ErrProfileNotFound is returned by SetProfileIdentity for an unknown profile.
var ErrProfileNotFound = errors.New("profile not found")

// SetProfileIdentity replaces only the four identity fields of an existing
// profile, under the config lock, so a concurrent save of another field is not
// clobbered by a stale whole-delta copy.
func SetProfileIdentity(name string, id ProfileIdentity) error {
	if err := ValidateProfileName(name); err != nil {
		return err
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		delta, ok := cfg.Profiles[name]
		if !ok {
			return ErrProfileNotFound
		}
		delta.GitName, delta.GitEmail = id.GitName, id.GitEmail
		delta.GitSSHKey, delta.ClaudeConfigDir = id.GitSSHKey, id.ClaudeConfigDir
		cfg.Profiles[name] = delta
		return nil
	})
}

func DeleteProfile(name string) error {
	if err := ValidateProfileName(name); err != nil {
		return err
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Profiles == nil {
			return nil
		}
		delete(cfg.Profiles, name)
		if len(cfg.Profiles) == 0 {
			cfg.Profiles = nil
		}
		return nil
	})
}

func RenameProfile(oldName, newName string) error {
	if err := ValidateProfileName(oldName); err != nil {
		return err
	}
	if err := ValidateProfileName(newName); err != nil {
		return err
	}
	if oldName == newName {
		return nil
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Profiles == nil {
			return fmt.Errorf("profile %q not found", oldName)
		}
		delta, ok := cfg.Profiles[oldName]
		if !ok {
			return fmt.Errorf("profile %q not found", oldName)
		}
		if _, exists := cfg.Profiles[newName]; exists {
			return fmt.Errorf("profile %q already exists", newName)
		}
		cfg.Profiles[newName] = delta
		delete(cfg.Profiles, oldName)
		return nil
	})
}

func GetProfile(name string) (ProfileDelta, bool) {
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return ProfileDelta{}, false
	}
	if cfg.Profiles == nil {
		return ProfileDelta{}, false
	}
	delta, ok := cfg.Profiles[name]
	return delta, ok
}

func LoadOcodeConfigCopy() (*OcodeConfig, error) {
	return loadFullOcodeConfig()
}

func ListProfiles() []string {
	cfg, err := loadFullOcodeConfig()
	if err != nil || cfg.Profiles == nil {
		return nil
	}
	names := make([]string, 0, len(cfg.Profiles))
	for n := range cfg.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func GetProfileProviderAPIKey(profile, providerID string) string {
	cfg, err := loadFullOcodeConfig()
	if err != nil || cfg.Profiles == nil {
		return ""
	}
	delta, ok := cfg.Profiles[profile]
	if !ok || delta.Provider == nil {
		return ""
	}
	raw, ok := delta.Provider[providerID]
	if !ok {
		return ""
	}
	m, ok := raw.(map[string]interface{})
	if !ok {
		return ""
	}
	opts, ok := m["options"].(map[string]interface{})
	if !ok {
		return ""
	}
	apiKeyVal, ok := opts["apiKey"]
	if !ok {
		return ""
	}
	rawKey, ok := apiKeyVal.(string)
	if !ok {
		return ""
	}
	if strings.HasPrefix(rawKey, "{env:") && strings.HasSuffix(rawKey, "}") {
		envVar := strings.TrimSuffix(strings.TrimPrefix(rawKey, "{env:"), "}")
		return os.Getenv(envVar)
	}
	return rawKey
}

func SaveOcodePermissions(permissions PermissionConfig) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		// Preserve the on-disk auto-permission block (model, grants, context
		// limits) when persisting permissions. ExportConfig only carries
		// `enabled`; model/grants/limits are owned elsewhere and would otherwise
		// be erased here by a session whose in-memory snapshot predates them (or a
		// concurrent session). The caller is authoritative only for `enabled` and
		// `grants`. The auto-permission `model` is owned EXCLUSIVELY by
		// SavePermissionModel (the /permissions model command): a permissions write
		// must never set or clear it, or a session that merely toggled a tool rule
		// would clobber a model another concurrent session selected on disk.
		if permissions.Auto != nil {
			merged := AutoPermissionConfig{}
			if cfg.Permissions.Auto != nil {
				merged = *cfg.Permissions.Auto // start from disk: preserves model + limits
			}
			merged.Enabled = permissions.Auto.Enabled
			if permissions.Auto.Grants != nil {
				merged.Grants = permissions.Auto.Grants
			}
			permissions.Auto = &merged
		} else if cfg.Permissions.Auto != nil {
			// This session never had an auto block but disk gained one (a concurrent
			// session wrote it). We hold no authoritative opinion on it — not even
			// `enabled` — so preserve the disk block verbatim.
			permissions.Auto = cfg.Permissions.Auto
		}
		// Preserve the disk blocks a stale snapshot does not carry, the same
		// stale-snapshot protection as Auto: a caller exporting only tools/bash
		// must not wipe content_guard or allowed_hosts.
		if permissions.ContentGuard == nil {
			permissions.ContentGuard = cfg.Permissions.ContentGuard
		}
		if permissions.AllowedHosts == nil {
			permissions.AllowedHosts = cfg.Permissions.AllowedHosts
		}
		cfg.Permissions = permissions
		return nil
	})
}

// SaveMaxSteps persists the max steps setting to the ocode config.
// 0 or negative clears the override (unlimited, default cap of 100 applies).
func SaveMaxSteps(n int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.MaxSteps = n
		return nil
	})
}

// SaveOcodeRecapConfig persists the /recap model selection and timeout.
func SaveOcodeRecapConfig(model string, enabled bool, timeoutSeconds int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.RecapModel = model
		cfg.RecapModelEnabled = enabled
		cfg.RecapTimeoutSeconds = timeoutSeconds
		return nil
	})
}

// SaveMaxConcurrentAgents persists the max-concurrent-subagents limit.
// n <= 0 is stored as 0, meaning unlimited.
func SaveMaxConcurrentAgents(n int) error {
	if n < 0 {
		n = 0
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.MaxConcurrentAgents = n
		return nil
	})
}

// SaveAutoPermissionEnabled persists only the auto-permission `enabled` flag
// using load-modify-write, so it cannot clobber a concurrent session's
// model/grants/tool rules the way a wholesale config write would.
func SaveAutoPermissionEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Permissions.Auto == nil {
			cfg.Permissions.Auto = &AutoPermissionConfig{}
		}
		cfg.Permissions.Auto.Enabled = enabled
		return nil
	})
}

// extraAllowedPathsRoot resolves the project root that owns
// .ocode/settings.json for extra-path reads and writes. A subfolder walks up
// to the enclosing project (git/opencode.json); with no project marker the
// directory itself is used.
func extraAllowedPathsRoot(root string) string {
	root = expandHomeRoot(root)
	if root == "" {
		return ""
	}
	if found := FindProjectRootFrom(root); found != "" {
		return found
	}
	return root
}

// LoadProjectExtraAllowedPaths reads extra_allowed_paths from a project's
// .ocode/settings.json. A missing project root or file returns nil, nil.
func LoadProjectExtraAllowedPaths(root string) ([]string, error) {
	path := ProjectSettingsPathForRoot(extraAllowedPathsRoot(root))
	if path == "" {
		return nil, nil
	}
	return loadProjectSettings(path)
}

// UpdateProjectExtraAllowedPaths performs a locked read-modify-write of one
// project's extra_allowed_paths. The lock lives next to settings.json so two
// projects never contend and two writers on one project serialize.
func UpdateProjectExtraAllowedPaths(root string, fn func([]string) ([]string, error)) ([]string, error) {
	path := ProjectSettingsPathForRoot(extraAllowedPathsRoot(root))
	if path == "" {
		return nil, fmt.Errorf("empty project root")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create .ocode directory: %w", err)
	}
	unlock, err := lockFilePath(path + ".lock")
	if err != nil {
		return nil, err
	}
	defer unlock()
	paths, err := loadProjectSettings(path)
	if err != nil {
		return nil, err
	}
	paths, err = fn(slices.Clone(paths))
	if err != nil {
		return nil, err
	}
	if err := saveProjectSettings(path, paths); err != nil {
		return nil, err
	}
	return paths, nil
}

// AddProjectExtraAllowedPath appends one root to a project's extra_allowed_paths.
// same compares entries by normalized path; a root already present is a no-op.
func AddProjectExtraAllowedPath(root, path string, same func(a, b string) bool) ([]string, error) {
	return UpdateProjectExtraAllowedPaths(root, func(paths []string) ([]string, error) {
		if !slices.ContainsFunc(paths, func(e string) bool { return same(e, path) }) {
			paths = append(paths, path)
		}
		return paths, nil
	})
}

// RemoveProjectExtraAllowedPath deletes every entry naming the same root as
// path from a project's extra_allowed_paths.
func RemoveProjectExtraAllowedPath(root, path string, same func(a, b string) bool) ([]string, error) {
	return UpdateProjectExtraAllowedPaths(root, func(paths []string) ([]string, error) {
		return slices.DeleteFunc(paths, func(e string) bool { return same(e, path) }), nil
	})
}

// SaveProjectExtraAllowedPaths replaces one project's extra_allowed_paths.
func SaveProjectExtraAllowedPaths(root string, paths []string) ([]string, error) {
	return UpdateProjectExtraAllowedPaths(root, func([]string) ([]string, error) { return paths, nil })
}

// SaveOcodeUploadDir persists only the global upload directory.
func SaveOcodeUploadDir(uploadDir string) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.UploadDir = uploadDir
		return nil
	})
}

// autoGrantKey returns the identity used to de-duplicate auto-grants. Interpreter
// grants are keyed by the same exact source identity used by MatchInterpreterGrant:
// kind, language, source mode, command identity, path identity, and the relevant
// source hash.
func autoGrantKey(g AutoGrant) string {
	return strings.Join([]string{
		g.Kind, g.Language, g.SourceMode,
		g.NormalizedCommand, g.EntrypointPath,
		g.EntrypointSHA256, g.EmbeddedSourceSHA256,
		g.CWD,
	}, "\x00")
}

// SaveAutoGrant appends one narrow auto-grant to permissions.auto.grants using
// load-modify-write (no-op if an identical grant already exists), avoiding a
// wholesale config write that would drop concurrent changes to other fields.
func SaveAutoGrant(grant AutoGrant) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Permissions.Auto == nil {
			cfg.Permissions.Auto = &AutoPermissionConfig{}
		}
		key := autoGrantKey(grant)
		for _, existing := range cfg.Permissions.Auto.Grants {
			if autoGrantKey(existing) == key {
				return nil
			}
		}
		cfg.Permissions.Auto.Grants = append(cfg.Permissions.Auto.Grants, grant)
		return nil
	})
}

// RemoveAutoGrant deletes every persisted grant whose identity matches the
// given grant (kind, language, source mode, command, path, cwd, hashes). Used
// by the settings revoke path so a deletion survives process restart.
func RemoveAutoGrant(grant AutoGrant) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Permissions.Auto == nil {
			return nil
		}
		key := autoGrantKey(grant)
		kept := make([]AutoGrant, 0, len(cfg.Permissions.Auto.Grants))
		for _, existing := range cfg.Permissions.Auto.Grants {
			if autoGrantKey(existing) == key {
				continue
			}
			kept = append(kept, existing)
		}
		cfg.Permissions.Auto.Grants = kept
		return nil
	})
}

func SaveEditor(editor string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Editor = editor
		return nil
	})
}

// SaveUploadDir persists only the upload_dir field using load-modify-write so
// it cannot clobber a concurrent session's other config.
func SaveUploadDir(dir string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.UploadDir = dir
		return nil
	})
}

// hubBackendURL is the legacy production backend host that used to be an
// accepted value for backend_url. It is now scoped to the dedicated sync
// channel (sync_url / internal/sync) instead. NormalizeBackendURL returns
// ErrBackendURLIsHub when it sees this value so callers (API handlers, tests)
// can detect the migration case and emit a useful "use sync_url instead"
// message rather than a generic "invalid URL" error.
const hubBackendURL = "https://hub.mercstudio.com"

// ErrBackendURLIsHub is returned by NormalizeBackendURL when the caller
// supplies the legacy production hub URL (https://hub.mercstudio.com). That
// host is no longer valid for backend_url — it belongs in sync_url. Callers
// can errors.Is this to surface a migration hint.
var ErrBackendURLIsHub = errors.New("backend_url no longer accepts " + hubBackendURL + "; use sync_url instead")

// NormalizeBackendURL validates and normalizes a backend URL. Allowed values
// are empty (same-origin), http://localhost[:port], or http://127.0.0.1[:port]
// (optional trailing slash normalized away). backend_url redirects every
// /api/* call the frontend makes, so it must stay scoped to local dev
// origins — it is not the config/auth sync channel (that's the dedicated
// /api/sync/* flow in internal/sync, which talks to kakiit directly and
// never touches this setting).
// It rejects credentials, paths, query strings, fragments, wrong schemes,
// host-subdomain tricks, and malformed ports.
func NormalizeBackendURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	// Trim single trailing slash for normalization (but keep root slash handling below).
	if strings.HasSuffix(trimmed, "/") && trimmed != "/" {
		trimmed = strings.TrimSuffix(trimmed, "/")
	}
	// Use net/url parsing for localhost variants.
	u, err := parseBackendURL(trimmed)
	if err != nil {
		return "", err
	}
	// Only http scheme for localhost.
	if u.Scheme != "http" {
		// Legacy migration: the production hub host used to be a valid
		// backend_url. It now belongs in sync_url. Return a typed sentinel
		// so callers can emit a migration hint instead of a generic error.
		if u.Scheme == "https" && u.Hostname() == "hub.mercstudio.com" && (u.Path == "" || u.Path == "/") {
			return "", ErrBackendURLIsHub
		}
		return "", fmt.Errorf("backend_url must be http for localhost, got %q", u.Scheme)
	}
	// Reject userinfo.
	if u.User != nil {
		return "", fmt.Errorf("backend_url must not contain credentials")
	}
	// Reject path, query, fragment.
	if u.Path != "" && u.Path != "/" {
		return "", fmt.Errorf("backend_url must not contain a path")
	}
	if u.RawQuery != "" {
		return "", fmt.Errorf("backend_url must not contain a query string")
	}
	if u.Fragment != "" {
		return "", fmt.Errorf("backend_url must not contain a fragment")
	}
	// Host must be exactly localhost or 127.0.0.1 with optional port.
	hostname := u.Hostname()
	port := u.Port()
	if hostname != "localhost" && hostname != "127.0.0.1" {
		return "", fmt.Errorf("backend_url host must be localhost or 127.0.0.1")
	}
	// Validate port if present.
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("backend_url has invalid port %q", port)
		}
	}
	// Reconstruct normalized URL without path.
	if port != "" {
		return fmt.Sprintf("http://%s:%s", hostname, port), nil
	}
	return fmt.Sprintf("http://%s", hostname), nil
}

func parseBackendURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid backend_url %q: %w", raw, err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("backend_url must be an absolute URL, got %q", raw)
	}
	if strings.Contains(raw, "@") {
		return nil, fmt.Errorf("backend_url must not contain credentials")
	}
	return u, nil
}

// ValidateBackendURL is a convenience wrapper that only checks validity.
func ValidateBackendURL(raw string) error {
	_, err := NormalizeBackendURL(raw)
	return err
}

// SaveBackendURL persists the backend_url field after validation/normalization.
func SaveBackendURL(raw string) error {
	normalized, err := NormalizeBackendURL(raw)
	if err != nil {
		return err
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.BackendURL = normalized
		return nil
	})
}

// NormalizeSyncURL validates and normalizes the config/auth sync server URL
// (internal/sync's kakiit client). Unlike backend_url, this is meant to
// reach a real external host, so any https:// origin is allowed, plus
// http://localhost[:port] and http://127.0.0.1[:port] for local kakiit dev.
// Empty means "use the default" (OCODE_SYNC_URL env, then the production
// hub — see internal/sync.DefaultBaseURL). Rejects credentials, paths,
// query strings, and fragments — the sync client appends its own
// /api/ocode/... paths onto whatever origin this resolves to.
func NormalizeSyncURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.HasSuffix(trimmed, "/") && trimmed != "/" {
		trimmed = strings.TrimSuffix(trimmed, "/")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid sync_url %q: %w", trimmed, err)
	}
	if u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("sync_url must be an absolute URL, got %q", trimmed)
	}
	if u.User != nil || strings.Contains(trimmed, "@") {
		return "", fmt.Errorf("sync_url must not contain credentials")
	}
	if u.Path != "" && u.Path != "/" {
		return "", fmt.Errorf("sync_url must not contain a path")
	}
	if u.RawQuery != "" {
		return "", fmt.Errorf("sync_url must not contain a query string")
	}
	if u.Fragment != "" {
		return "", fmt.Errorf("sync_url must not contain a fragment")
	}
	hostname := strings.ToLower(u.Hostname())
	switch u.Scheme {
	case "https":
		// Any host is allowed over https — this is expected to reach a real
		// external kakiit deployment, not just localhost.
	case "http":
		if hostname != "localhost" && hostname != "127.0.0.1" {
			return "", fmt.Errorf("sync_url must be https, except http://localhost or http://127.0.0.1 for local dev")
		}
	default:
		return "", fmt.Errorf("sync_url scheme must be http or https, got %q", u.Scheme)
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", fmt.Errorf("sync_url has invalid port %q", port)
		}
		return fmt.Sprintf("%s://%s:%s", u.Scheme, hostname, port), nil
	}
	return fmt.Sprintf("%s://%s", u.Scheme, hostname), nil
}

// ValidateSyncURL is a convenience wrapper that only checks validity.
func ValidateSyncURL(raw string) error {
	_, err := NormalizeSyncURL(raw)
	return err
}

// SaveSyncURL persists the sync_url field after validation/normalization,
// using load-modify-write so it cannot clobber a concurrent session's other
// config (see withOcodeConfigLock).
func SaveSyncURL(raw string) error {
	normalized, err := NormalizeSyncURL(raw)
	if err != nil {
		return err
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.SyncURL = normalized
		return nil
	})
}

// DefaultFakeAgent is the harness identity ocode presents by default.
const DefaultFakeAgent = "ocode"

// FakeAgentPresets lists the harness identities /fake-agent and the
// Settings UI accept. Canonical ids only; NormalizeFakeAgent maps
// user-facing aliases onto these.
func FakeAgentPresets() []string {
	return []string{"ocode", "opencode", "claude-code", "cline", "kilo-code", "codex"}
}

// NormalizeFakeAgent canonicalizes a harness name. Empty means default
// (ocode). Accepts case-insensitive ids plus common aliases:
// "claudecode", "claude_code", "claude" → claude-code;
// "kilo", "kilocode", "kilo_code" → kilo-code;
// "codex-cli", "codex_cli", "openai-codex" → codex;
// "" → ocode.
func NormalizeFakeAgent(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultFakeAgent, nil
	}
	lowered := strings.ToLower(trimmed)
	canonical := strings.ReplaceAll(strings.ReplaceAll(lowered, "_", "-"), " ", "-")
	switch canonical {
	case "ocode":
		return "ocode", nil
	case "opencode", "opencode-ai":
		return "opencode", nil
	case "claude-code", "claudecode", "claude-code-cli", "claude":
		return "claude-code", nil
	case "cline":
		return "cline", nil
	case "kilo-code", "kilocode", "kilo", "kilo-code-ai", "kilocode-ai":
		return "kilo-code", nil
	case "codex", "codex-cli", "openai-codex", "codexcli":
		return "codex", nil
	default:
		return "", fmt.Errorf("unknown fake_agent %q (want one of: ocode, opencode, claude-code, cline, kilo-code, codex)", raw)
	}
}

// SaveFakeAgent persists the fake_agent harness identity after
// normalization, using load-modify-write so it cannot clobber a concurrent
// session's other config (see withOcodeConfigLock).
func SaveFakeAgent(raw string) error {
	normalized, err := NormalizeFakeAgent(raw)
	if err != nil {
		return err
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.FakeAgent = normalized
		return nil
	})
}

// SaveDiscoveryEnabled persists only the discovery.enabled flag using
// load-modify-write so it cannot clobber a concurrent session's other config.
func SaveDiscoveryEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Discovery.Enabled = enabled
		return nil
	})
}

// SaveQueryEmbeddingModel persists the discovery embedding model + backend.
// An empty backend preserves the existing on-disk value.
func SaveQueryEmbeddingModel(modelID, backend string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Discovery.EmbeddingModel = modelID
		if backend != "" {
			cfg.Discovery.EmbeddingBackend = backend
		}
		return nil
	})
}

// SaveDiscoveryIgnorePaths persists the discovery ignore-paths list.
func SaveDiscoveryIgnorePaths(paths []string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Discovery.IgnorePaths = paths
		return nil
	})
}

// SaveLocalModelStatus persists the local model download status.
func SaveLocalModelStatus(status string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Discovery.LocalModelStatus = status
		return nil
	})
}

// assignLocalModelPorts gives every port-less entry of models a port, in place.
//
// When no entry has a port yet (a pure legacy config), each entry gets
// LocalModelPortRangeStart plus its index in the sorted id list: the scheme the
// old sorted-index assignment used, so a server already running on that port
// stays adoptable. Otherwise each unassigned entry takes the lowest port in the
// range that no other entry holds, processing unassigned ids in sorted order.
// Assigned ports are never changed. It is deterministic and errors, naming the
// range, when the range is exhausted.
func assignLocalModelPorts(models map[string]LocalModelConfig) error {
	ids := make([]string, 0, len(models))
	anyAssigned := false
	for id, lm := range models {
		ids = append(ids, id)
		if lm.Port != 0 {
			anyAssigned = true
		}
	}
	sort.Strings(ids)
	exhausted := fmt.Errorf("no free local-model port: all %d ports in %d-%d are in use",
		LocalModelPortRangeSize, LocalModelPortRangeStart, LocalModelPortRangeStart+LocalModelPortRangeSize-1)

	if !anyAssigned {
		if len(ids) > LocalModelPortRangeSize {
			return exhausted
		}
		for i, id := range ids {
			lm := models[id]
			lm.Port = LocalModelPortRangeStart + i
			models[id] = lm
		}
		return nil
	}

	used := make(map[int]bool, len(models))
	for _, lm := range models {
		if lm.Port != 0 {
			used[lm.Port] = true
		}
	}
	for _, id := range ids {
		lm := models[id]
		if lm.Port != 0 {
			continue
		}
		port := 0
		for p := LocalModelPortRangeStart; p < LocalModelPortRangeStart+LocalModelPortRangeSize; p++ {
			if !used[p] {
				port = p
				break
			}
		}
		if port == 0 {
			return exhausted
		}
		used[port] = true
		lm.Port = port
		models[id] = lm
	}
	return nil
}

// SaveLocalModelConfig persists (creating or updating) one registered local
// chat model's enabled flag, concurrent-slot limit, and context-size cap,
// using load-modify-write so it cannot clobber a concurrent session's other
// config. An existing entry keeps its port; a new entry gets one.
func SaveLocalModelConfig(modelID string, enabled bool, maxParallel, contextSize int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.LocalModels == nil {
			cfg.LocalModels = map[string]LocalModelConfig{}
		}
		// Complete the existing ports before the new id joins the map. On a
		// legacy file the new id must not enter the sorted list and shift the
		// ports the running servers already use.
		if err := assignLocalModelPorts(cfg.LocalModels); err != nil {
			return err
		}
		cfg.LocalModels[modelID] = LocalModelConfig{
			Enabled:     enabled,
			MaxParallel: maxParallel,
			ContextSize: contextSize,
			Port:        cfg.LocalModels[modelID].Port,
		}
		return assignLocalModelPorts(cfg.LocalModels)
	})
}

// DeleteLocalModelConfig removes a registered local chat model entirely
// (distinct from disabling it — this forgets the MaxParallel setting and the
// port too; the freed port is reused by the next new model). Ports are
// completed first, so on a legacy file the survivors keep their ports.
func DeleteLocalModelConfig(modelID string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if err := assignLocalModelPorts(cfg.LocalModels); err != nil {
			return err
		}
		delete(cfg.LocalModels, modelID)
		return nil
	})
}

// RegisteredLocalModelIDs returns the sorted list of all registered local
// chat model ids, loaded FRESH from disk rather than any in-memory config
// cache. It is a membership source only; ports come from LocalModelPort.
func RegisteredLocalModelIDs() ([]string, error) {
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(cfg.LocalModels))
	for id := range cfg.LocalModels {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

// LocalModelConfigFor returns modelID's registered config, loaded FRESH from
// disk (same rationale as RegisteredLocalModelIDs — a per-request concurrency
// gate must see another process's latest max_parallel, not a stale in-memory
// snapshot). ok is false if modelID is not registered.
func LocalModelConfigFor(modelID string) (lm LocalModelConfig, ok bool, err error) {
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return LocalModelConfig{}, false, err
	}
	lm, ok = cfg.LocalModels[modelID]
	return lm, ok, nil
}

// LocalModelConfigs returns every registered local chat model, loaded FRESH
// from disk, with each port assigned (see ensureLocalModelPorts). The Models
// view reads it on every request, so it never sees an in-memory snapshot.
func LocalModelConfigs() (map[string]LocalModelConfig, error) {
	return ensureLocalModelPorts()
}

// ensureLocalModelPorts returns the registered local models, loaded FRESH from
// disk, with every port assigned. If any entry is still port-less (a legacy
// file), the assignment is persisted under withOcodeConfigLock first, so the
// port a caller sees is the one that stays on disk.
func ensureLocalModelPorts() (map[string]LocalModelConfig, error) {
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return nil, err
	}
	portless := false
	for _, lm := range cfg.LocalModels {
		if lm.Port == 0 {
			portless = true
			break
		}
	}
	if !portless {
		return cfg.LocalModels, nil
	}
	var out map[string]LocalModelConfig
	err = withOcodeConfigLock(func(c *OcodeConfig) error {
		if err := assignLocalModelPorts(c.LocalModels); err != nil {
			return err
		}
		out = c.LocalModels
		return nil
	})
	return out, err
}

// LocalModelPort returns the persisted TCP port of modelID's chat server. A
// legacy entry with no port is assigned one and the assignment is written to
// disk first. It errors if modelID is not registered.
func LocalModelPort(modelID string) (int, error) {
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return 0, err
	}
	lm, ok := cfg.LocalModels[modelID]
	if !ok {
		return 0, fmt.Errorf("model %q is not registered", modelID)
	}
	if lm.Port != 0 {
		return lm.Port, nil
	}
	models, err := ensureLocalModelPorts()
	if err != nil {
		return 0, err
	}
	lm, ok = models[modelID]
	if !ok {
		return 0, fmt.Errorf("model %q is not registered", modelID)
	}
	return lm.Port, nil
}

// LocalModelForPort is the reverse of LocalModelPort: it returns the registered
// local model listening on port, from a fresh disk read. ok is false when no
// model holds that port. Legacy entries are assigned and persisted first.
func LocalModelForPort(port int) (id string, lm LocalModelConfig, ok bool, err error) {
	models, err := ensureLocalModelPorts()
	if err != nil {
		return "", LocalModelConfig{}, false, err
	}
	if port == 0 {
		return "", LocalModelConfig{}, false, nil
	}
	for mid, m := range models {
		if m.Port == port {
			return mid, m, true, nil
		}
	}
	return "", LocalModelConfig{}, false, nil
}

// SaveOcodeASTPlugin persists the enabled state of the opt-in "ast" tool.
func SaveOcodeASTPlugin(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Plugins.AST = enabled
		return nil
	})
}

// SaveIDEMode persists only the ide_mode field using load-modify-write so it
// cannot clobber a concurrent session's other config.
func SaveIDEMode(mode string) error {
	switch mode {
	case IDEModeOff, IDEModeClaude:
	default:
		return fmt.Errorf("invalid ide_mode: %q (valid: %s, %s)", mode, IDEModeOff, IDEModeClaude)
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.IDEMode = mode
		return nil
	})
}

func SaveEditorMode(mode string) error {
	switch mode {
	case EditorModeExternal, EditorModeTmuxSplit, EditorModeTmuxWindow:
	default:
		return fmt.Errorf("invalid editor_mode: %q (valid: %s, %s, %s)", mode, EditorModeExternal, EditorModeTmuxSplit, EditorModeTmuxWindow)
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.EditorMode = mode
		return nil
	})
}

func init() {
	// Config saves always target the global path (see ActiveOcodeConfigPath),
	// so backups must live next to it, not in a cwd-relative ".opencode" dir
	// that may be read-only for the desktop/web server process.
	if path, err := getGlobalOcodeConfigPath(); err == nil {
		snapshot.SetGlobalBaseDir(filepath.Join(filepath.Dir(path), "snapshots"))
	}
}

func getGlobalOcodeConfigPath() (string, error) {
	dir, err := GlobalConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ocodeconfig.json"), nil
}

func getProjectOcodeConfigPath() (string, error) {
	dir, err := findProjectConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "ocodeconfig.json"), nil
}

func ActiveOcodeConfigPath() (string, error) {
	return getGlobalOcodeConfigPath()
}

// SaveLastModel persists the last used provider/model string into the ocodeconfig.json
// file so it can be restored across sessions.
func SaveLastModel(providerModel string) error {
	// A model id without a "provider/model" or "provider:model" separator
	// cannot be resolved back to a provider by agent.NewClient — restoring it
	// on the next start makes every bootstrap fail with a misleading
	// "no API key for provider openai" refusal (observed 2026-08-23 with a
	// bare "gpt-4o-mini" landing here). Persisting is allowed (callers rely
	// on the UI reflecting the pick), but the bad value is called out so the
	// writer can be identified from the log.
	if !strings.Contains(providerModel, "/") && !strings.Contains(providerModel, ":") {
		log.Printf("config: saving last_model %q without a provider prefix; this model will not resolve on next start", providerModel)
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		raw, _ := json.Marshal(providerModel)
		cfg.Extra[lastModelKey] = json.RawMessage(raw)
		return nil
	})
}

// GetLastModel retrieves the last saved provider/model string from ocodeconfig.json.
// Returns empty string if not set.
func GetLastModel() string {
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return ""
	}
	if raw, ok := cfg.Extra[lastModelKey]; ok {
		var val string
		if err := json.Unmarshal(raw, &val); err == nil && val != "" {
			return val
		}
	}
	return ""
}

// ThinkingBudgetLevels lists the supported reasoning-effort token budgets in
// ascending order. Index 0 is "off" (no extended thinking). Shared by the TUI
// (ctrl+d cycle, /effort command, sidebar "reason:" line) and the web/desktop
// server (TUIStatus.ThinkingBudget + /api/config/thinking-budget) so both
// surfaces agree on the level set.
var ThinkingBudgetLevels = []int{0, 1024, 8000, 16000, 32000, 65536}

// ThinkingBudgetLabels names each ThinkingBudgetLevels entry, used for the
// "reason: <label>" display and the /effort + web API level names.
var ThinkingBudgetLabels = []string{"off", "low", "med", "high", "xhigh", "max"}

// ThinkingBudgetForLabel maps an effort level name (off/low/med/high/xhigh/max,
// plus the aliases none/medium and a level's exact token value) to its token
// budget. Shared by the -effort CLI flags and the TUI /effort command so every
// surface accepts the same level names.
func ThinkingBudgetForLabel(label string) (int, bool) {
	l := strings.ToLower(strings.TrimSpace(label))
	switch l {
	case "none":
		l = "off"
	case "medium":
		l = "med"
	}
	for i, name := range ThinkingBudgetLabels {
		if l == name || l == strconv.Itoa(ThinkingBudgetLevels[i]) {
			return ThinkingBudgetLevels[i], true
		}
	}
	return 0, false
}

// ThinkingLevelIndexForBudget returns the index into ThinkingBudgetLevels for
// budget, defaulting to 0 ("off") when budget is not one of the known levels.
func ThinkingLevelIndexForBudget(budget int) int {
	for i, level := range ThinkingBudgetLevels {
		if level == budget {
			return i
		}
	}
	return 0
}

// SaveLastThinkingBudget persists the last used thinking budget into ocodeconfig.json
// so it can be restored across sessions.
func SaveLastThinkingBudget(budget int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		raw, _ := json.Marshal(budget)
		cfg.Extra[lastThinkingBudgetKey] = json.RawMessage(raw)
		return nil
	})
}

// GetLastThinkingBudget retrieves the last saved thinking budget from
// ocodeconfig.json. Returns 0 if not set.
func GetLastThinkingBudget() int {
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return 0
	}
	if raw, ok := cfg.Extra[lastThinkingBudgetKey]; ok {
		var val int
		if err := json.Unmarshal(raw, &val); err == nil && val >= 0 {
			return val
		}
	}
	return 0
}

// loadFullOcodeConfig loads the global ocode config only.
// Used by Save* functions to load current state before modifying a specific field.
// Project paths are NOT merged here — merging would cause them to be written back
// to the global config on every save, leaking per-project paths into the global file.
func loadFullOcodeConfig() (*OcodeConfig, error) {
	ocode := defaultOcodeConfig()

	globalPath, err := getGlobalOcodeConfigPath()
	if err == nil {
		if err := loadOcodeConfigFile(globalPath, &ocode); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}

	return &ocode, nil
}

func SaveTUITheme(theme string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TUI.Theme = theme
		return nil
	})
}

func SaveAdvisorModel(providerModel string) error {
	if providerModel != "" {
		if provider, model := SplitProviderModel(providerModel); provider == "" || model == "" {
			return fmt.Errorf("advisor model must be in provider/model format")
		}
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if providerModel == "" {
			// Reset only the model/provider fields, not the entire advisor
			// block. Resetting the whole struct would silently restore the
			// default checkpoints (["done"]) and re-enable the advisor,
			// which couples unrelated policy state to the model-picker command.
			def := defaultAdvisorConfig()
			cfg.Advisor.Provider = def.Provider
			cfg.Advisor.Model = def.Model
			cfg.Advisor.ClaudeCode = def.ClaudeCode
			return nil
		}
		provider, model := SplitProviderModel(providerModel)
		cfg.Advisor.Provider = provider
		cfg.Advisor.Model = model
		cfg.Advisor.ClaudeCode = (provider == "claude-code")
		return nil
	})
}

// SaveDocPromptEnabled persists the doc-prompt toggle to config.
func SaveDocPromptEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.DocPromptEnabled = enabled
		return nil
	})
}

// SaveProfileDebug persists the profile debug toggle to config.
func SaveProfileDebug(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.ProfileDebug = enabled
		return nil
	})
}

// SaveAdvisorEnabled persists the advisor enabled/disabled state to config.
func SaveAdvisorEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Advisor.Enabled = enabled
		return nil
	})
}

// SaveTerminalScrollbackLines persists the interactive terminal's scrollback
// limit using the same locked read-modify-write path as other config setters.
func SaveTerminalScrollbackLines(lines int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TerminalScrollbackLines = NormalizeTerminalScrollbackLines(lines)
		return nil
	})
}

// SaveTerminalFontFamily persists the interactive terminal's font family using
// the same locked read-modify-write path as other config setters. An empty
// fontFamily clears the override (frontend falls back to its built-in default
// monospace stack).
func SaveTerminalFontFamily(fontFamily string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TerminalFontFamily = strings.TrimSpace(fontFamily)
		return nil
	})
}

// SaveTerminalFontSize persists the interactive terminal's font size using the
// same locked read-modify-write path as other config setters. A size <= 0
// clears the override so the size tracks the built-in default again.
func SaveTerminalFontSize(fontSize int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if fontSize <= 0 {
			cfg.TerminalFontSize = 0
			return nil
		}
		cfg.TerminalFontSize = NormalizeTerminalFontSize(fontSize)
		return nil
	})
}

// SaveTerminalShell persists the interactive terminal's shell binary using the
// same locked read-modify-write path as other config setters. An empty shell
// clears the override (the server falls back to $SHELL, then a platform
// default).
func SaveTerminalShell(shell string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TerminalShell = strings.TrimSpace(shell)
		return nil
	})
}

// SaveTerminalAppearanceSource persists whether the terminal follows the
// user's Ghostty configuration ("ghostty") or ocode's own settings ("ocode").
func SaveTerminalAppearanceSource(source string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TerminalAppearanceSource = NormalizeTerminalAppearanceSource(source)
		return nil
	})
}

// SaveTerminalCellWidthPercent persists the cell-width delta for the "ocode"
// appearance source (100 = the font's natural width).
func SaveTerminalCellWidthPercent(percent float64) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TerminalCellWidthPercent = storedTerminalCellPercent(percent, DefaultTerminalCellWidthPercent)
		return nil
	})
}

// SaveTerminalCellHeightPercent persists the cell-height delta for the "ocode"
// appearance source (100 = the font's natural height).
func SaveTerminalCellHeightPercent(percent float64) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TerminalCellHeightPercent = storedTerminalCellPercent(percent, DefaultTerminalCellHeightPercent)
		return nil
	})
}

// SaveTerminalTheme persists the Ghostty theme name used when the "ocode"
// appearance source is selected. An empty name keeps ocode's built-in palette.
func SaveTerminalTheme(name string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.TerminalTheme = strings.TrimSpace(name)
		return nil
	})
}

// TerminalConfigDelta is a SUBSET of the terminal settings to persist. A nil
// field keeps its stored value, so a caller sends only what the user changed.
type TerminalConfigDelta struct {
	ScrollbackLines   *int
	FontFamily        *string
	FontSize          *int
	Shell             *string
	AppearanceSource  *string
	CellWidthPercent  *float64
	CellHeightPercent *float64
	Theme             *string
}

// TerminalConfigValues are the terminal settings as stored after a save, already
// normalized. Callers adopt these instead of re-reading the file (or
// re-normalizing the request), so memory and disk cannot disagree.
type TerminalConfigValues struct {
	ScrollbackLines   int
	FontFamily        string
	FontSize          int
	Shell             string
	AppearanceSource  string
	CellWidthPercent  float64
	CellHeightPercent float64
	Theme             string
}

// SaveTerminalConfig persists every provided terminal setting in ONE
// transaction: one lock, one load, one write, one OnConfigSaved.
//
// The per-field savers each repeated that cycle, so a single PUT rewrote and
// re-fenced the config file once per field and could fail after persisting a
// prefix of them. Batching keeps the property that mattered — concurrent
// updates serialize on the config-file lock, so no caller decides from a stale
// pre-read snapshot — while making the save all-or-nothing.
func SaveTerminalConfig(delta TerminalConfigDelta) (TerminalConfigValues, error) {
	var out TerminalConfigValues
	err := withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if delta.ScrollbackLines != nil {
			cfg.TerminalScrollbackLines = NormalizeTerminalScrollbackLines(*delta.ScrollbackLines)
		}
		if delta.FontFamily != nil {
			cfg.TerminalFontFamily = strings.TrimSpace(*delta.FontFamily)
		}
		if delta.FontSize != nil {
			if *delta.FontSize <= 0 {
				cfg.TerminalFontSize = 0
			} else {
				cfg.TerminalFontSize = NormalizeTerminalFontSize(*delta.FontSize)
			}
		}
		if delta.Shell != nil {
			cfg.TerminalShell = strings.TrimSpace(*delta.Shell)
		}
		if delta.AppearanceSource != nil {
			cfg.TerminalAppearanceSource = NormalizeTerminalAppearanceSource(*delta.AppearanceSource)
		}
		if delta.CellWidthPercent != nil {
			cfg.TerminalCellWidthPercent = storedTerminalCellPercent(*delta.CellWidthPercent, DefaultTerminalCellWidthPercent)
		}
		if delta.CellHeightPercent != nil {
			cfg.TerminalCellHeightPercent = storedTerminalCellPercent(*delta.CellHeightPercent, DefaultTerminalCellHeightPercent)
		}
		if delta.Theme != nil {
			cfg.TerminalTheme = strings.TrimSpace(*delta.Theme)
		}
		out = TerminalConfigValues{
			ScrollbackLines:   cfg.TerminalScrollbackLines,
			FontFamily:        cfg.TerminalFontFamily,
			FontSize:          cfg.TerminalFontSize,
			Shell:             cfg.TerminalShell,
			AppearanceSource:  cfg.TerminalAppearanceSource,
			CellWidthPercent:  cfg.TerminalCellWidthPercent,
			CellHeightPercent: cfg.TerminalCellHeightPercent,
			Theme:             cfg.TerminalTheme,
		}
		return nil
	})
	if err != nil {
		return TerminalConfigValues{}, err
	}
	return out, nil
}

// SaveMemoryEnabled persists the memory prompt-injection toggle to config.
func SaveMemoryEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.MemoryEnabled = enabled
		return nil
	})
}

// ResolveRedactionMode returns the effective redaction mode for a RedactionConfig.
// When Mode is set it wins; when empty the legacy SkipLLMIfClean is consulted
// (false → "full", true/nil → "lenient"). Returns "lenient" as the ultimate default.
func ResolveRedactionMode(rc RedactionConfig) string {
	if rc.Mode != "" {
		return rc.Mode
	}
	// Legacy back-compat: skip_llm_if_clean=false → "full"
	if rc.SkipLLMIfClean != nil && !*rc.SkipLLMIfClean {
		return "full"
	}
	return "lenient"
}

// piiCategories is the closed set of PII categories the redaction detector
// understands. Wire and in-memory values must match these exactly.
var piiCategories = []string{"contact", "financial", "identity", "legal", "network", "money"}

// ValidatePIICategories rejects names outside piiCategories and duplicate
// names. An empty or nil list is valid: every category is opt-in.
func ValidatePIICategories(names []string) error {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if !slices.Contains(piiCategories, name) {
			return fmt.Errorf("unknown pii category %q (want one of %s)", name, strings.Join(piiCategories, ", "))
		}
		if seen[name] {
			return fmt.Errorf("duplicate pii category %q", name)
		}
		seen[name] = true
	}
	return nil
}

// SaveSecurityRedaction persists the security.redaction config via a targeted load-modify-save.
func SaveSecurityRedaction(mutate func(*RedactionConfig)) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		mutate(&cfg.Security.Redaction)
		return ValidatePIICategories(cfg.Security.Redaction.PIICategories)
	})
}

// DefaultAdvisorConfig returns the default advisor configuration.
func DefaultAdvisorConfig() AdvisorConfig {
	return defaultAdvisorConfig()
}

// DefaultAdvisorProvider returns the default advisor provider name.
func DefaultAdvisorProvider() string {
	return defaultAdvisorConfig().Provider
}

// DefaultAdvisorModelName returns the default advisor model name (without provider prefix).
func DefaultAdvisorModelName() string {
	return defaultAdvisorConfig().Model
}

// SplitProviderModel splits "provider/model" into (provider, model).
// If no "/" separator is present, provider is empty.

func SplitProviderModel(s string) (string, string) {
	if parts := strings.SplitN(s, "/", 2); len(parts) == 2 {
		return parts[0], parts[1]
	}
	return "", s
}

// QualifiedModel renders the advisor's model as the single "provider/model"
// string the runtime resolves with. An empty result means "use the built-in
// default" — callers must treat that as a real value, not as "unset", because
// a session pinned to the default must not fall through to whatever the
// process-wide default has since become.
func (a AdvisorConfig) QualifiedModel() string {
	if a.Model == "" {
		return ""
	}
	if a.Provider != "" {
		return a.Provider + "/" + a.Model
	}
	return a.Model
}

func SaveSmallModel(model string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.SmallModel = model
		return nil
	})
}

// SaveSmallModelEnabled persists the small model enabled/disabled state to config.
func SaveSmallModelEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.SmallModelEnabled = enabled
		return nil
	})
}

// SaveRecapModel persists the recap model override to config.
// Set to empty string to clear the override and fall back to the small model.
func SaveRecapModel(model string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.RecapModel = model
		return nil
	})
}

// SaveRecapModelEnabled persists the recap model enabled/disabled state to config.
func SaveRecapModelEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.RecapModelEnabled = enabled
		return nil
	})
}

// SaveExplorerModel persists the explorer agent model override to config.
// Set to empty string to clear the override and fall back to the small model.
func SaveExplorerModel(model string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.ExplorerModel = model
		return nil
	})
}

// SaveOcodeSpeechSummary persists the speech-summary settings. A nil field is
// left at its current on-disk value, so the sidebar's gate checkbox and the
// model picker can each write only the key they own. The merge is done inside
// the cross-process lock against the config just re-read from disk — NOT
// against a caller's in-memory copy — so two quick writes cannot undo each
// other and a value another process wrote in between survives.
//
// It returns the merged pair as actually persisted, so the caller can echo the
// authoritative block the UI renders from.
func SaveOcodeSpeechSummary(model *string, enabled *bool) (string, bool, error) {
	var outModel string
	var outEnabled bool
	err := withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if model != nil {
			cfg.SpeechSummaryModel = strings.TrimSpace(*model)
		}
		if enabled != nil {
			cfg.SpeechSummaryEnabled = *enabled
		}
		outModel = cfg.SpeechSummaryModel
		outEnabled = cfg.SpeechSummaryEnabled
		return nil
	})
	return outModel, outEnabled, err
}

// SaveExplorerModelEnabled persists the explorer model enabled/disabled state to config.
func SaveExplorerModelEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.ExplorerModelEnabled = enabled
		return nil
	})
}

// SaveContextModel persists the context agent model override to config.
// Set to empty string to clear the override and fall back to the small model.
func SaveContextModel(model string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.ContextModel = model
		return nil
	})
}

// SaveContextModelEnabled persists the context model enabled/disabled state to config.
func SaveContextModelEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.ContextModelEnabled = enabled
		return nil
	})
}

// SaveAutoContinueEnabled persists the auto-continue enabled/disabled state to config.
func SaveAutoContinueEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.AutoContinueEnabled = enabled
		return nil
	})
}

// SaveAutoContinueModel persists the auto-continue judge model override.
// Empty clears it, meaning auto-continue only ever fires on the hard
// StepLimitHit signal (no extra LLM call).
func SaveAutoContinueModel(model string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.AutoContinueModel = model
		return nil
	})
}

// SavePulseModel persists the Pulse assistant's model slot. Empty clears it,
// so the assistant follows the default chat model.
func SavePulseModel(model string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.PulseModel = model
		return nil
	})
}

// SavePulseActivationModel persists the decision-judge model of the Pulse
// activation gate. Empty clears it, restoring the default (defaultJudgeModel).
func SavePulseActivationModel(model string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.PulseActivationModel = model
		return nil
	})
}

// SavePulseSystemPrompt persists the Pulse assistant's system prompt override.
// Empty clears it, restoring the built-in prompt.
func SavePulseSystemPrompt(prompt string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.PulseSystemPrompt = prompt
		return nil
	})
}

// SavePulseAutoReceive persists whether the Pulse assistant auto-receives stop
// indicators from other sessions.
func SavePulseAutoReceive(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.PulseAutoReceive = enabled
		return nil
	})
}

// SavePulseAutoGapMs persists the quiet-gap ms for Pulse auto-receive.
func SavePulseAutoGapMs(ms int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.PulseAutoGapMs = ms
		return nil
	})
}

// SavePulseAutoCompact persists whether the Pulse assistant auto-comacts its
// own context.
func SavePulseAutoCompact(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.PulseAutoCompact = enabled
		return nil
	})
}

// SavePulseCompactTokenThreshold persists the token threshold for Pulse
// auto-compaction.
func SavePulseCompactTokenThreshold(threshold int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.PulseCompactTokenThreshold = threshold
		return nil
	})
}

// SavePulseCompactPctThreshold persists the pct threshold for Pulse
// auto-compaction.
func SavePulseCompactPctThreshold(pct int) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.PulseCompactPctThreshold = pct
		return nil
	})
}

// SaveOcrConfig persists the full OCR configuration via load-modify-write.
// Only the OCR sub-tree is touched; all other fields are preserved from disk.
func SaveOcrConfig(ocrCfg ocr.OcrConfig) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Ocr = ocrCfg
		return nil
	})
}

// SaveOcrModel persists just the OCR model ID to config (legacy compatibility).
// Writes to whichever backend is currently active.
func SaveOcrModel(model string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Ocr.OpenAI.Model = model
		cfg.Ocr.Paddle.Variant = model
		return nil
	})
}

// SaveOcrEnabled persists just the OCR tool enabled/disabled state (legacy compatibility).
func SaveOcrEnabled(enabled bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Ocr.Enabled = enabled
		return nil
	})
}

// SavePinnedSkills persists the list of permanently-discovered skill names.
// The list lives under the discovery block in the config file — there is a
// single source of truth (`Discovery.PinnedSkills`) so load/save are symmetric.
func SavePinnedSkills(skills []string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Discovery.PinnedSkills = append([]string{}, skills...)
		return nil
	})
}

// SavePermissionModel persists the auto-permission model override.
// Set to empty string to clear the override: the judge then uses the default
// (typesafe/jev-1.16.0 when TypeSafe is connected, else the small model).
func SavePermissionModel(providerModel string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Permissions.Auto == nil {
			cfg.Permissions.Auto = &AutoPermissionConfig{Enabled: false}
		}
		cfg.Permissions.Auto.Model = providerModel
		return nil
	})
}

// SavePermissionModeSwitch persists the permission mode (normal/yolo/locked)
// via load-modify-write, so it cannot clobber a concurrent session's rules or
// auto-permission state.
func SavePermissionModeSwitch(mode string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Permissions.Mode = mode
		return nil
	})
}

// SaveSingleToolRule sets one entry in permissions.tools via load-modify-write.
// Only the named tool's entry is touched; all other rules and permissions fields
// are preserved from disk.
func SaveSingleToolRule(tool, level string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Permissions.Tools == nil {
			cfg.Permissions.Tools = make(map[string]string)
		}
		cfg.Permissions.Tools[tool] = level
		return nil
	})
}

// SaveSingleBashPrefixRule sets one entry in permissions.bash.prefixes via
// load-modify-write. Only the named prefix entry is touched.
func SaveSingleBashPrefixRule(prefix, level string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Permissions.Bash.Prefixes == nil {
			cfg.Permissions.Bash.Prefixes = make(map[string]string)
		}
		cfg.Permissions.Bash.Prefixes[prefix] = level
		return nil
	})
}

// DeleteBashPrefixRule removes one entry from permissions.bash.prefixes via
// load-modify-write. Only the named prefix is touched; every other rule and
// permissions field is preserved from disk. Deleting an absent prefix is a
// no-op, not an error — the Settings UI's Remove is idempotent.
func DeleteBashPrefixRule(prefix string) error {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return nil
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Permissions.Bash.Prefixes == nil {
			return nil
		}
		delete(cfg.Permissions.Bash.Prefixes, prefix)
		return nil
	})
}

// SaveBashAutoAllowPrefixEntry adds or removes a single entry from
// permissions.bash.auto_allow_prefixes via load-modify-write.
func SaveBashAutoAllowPrefixEntry(prefix string, add bool) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if add {
			for _, p := range cfg.Permissions.Bash.AutoAllowPrefixes {
				if p == prefix {
					return nil // already present
				}
			}
			cfg.Permissions.Bash.AutoAllowPrefixes = append(cfg.Permissions.Bash.AutoAllowPrefixes, prefix)
		} else {
			kept := cfg.Permissions.Bash.AutoAllowPrefixes[:0]
			for _, p := range cfg.Permissions.Bash.AutoAllowPrefixes {
				if p != prefix {
					kept = append(kept, p)
				}
			}
			cfg.Permissions.Bash.AutoAllowPrefixes = kept
		}
		return nil
	})
}

// SaveSingleBashPrefixMode sets one entry in permissions.bash.prefix_modes via
// load-modify-write. Only the named prefix mode entry is touched.
func SaveSingleBashPrefixMode(prefix, mode string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if cfg.Permissions.Bash.PrefixModes == nil {
			cfg.Permissions.Bash.PrefixModes = make(map[string]string)
		}
		cfg.Permissions.Bash.PrefixModes[prefix] = mode
		return nil
	})
}

// ResolveEditor returns the editor to use for opening files.
// Priority: ocodeconfig.json "editor" field > $VISUAL > $EDITOR > "vi"
func ResolveEditor(cfg *OcodeConfig) string {
	if cfg != nil && cfg.Editor != "" {
		return cfg.Editor
	}
	if v := os.Getenv("VISUAL"); v != "" {
		return v
	}
	if v := os.Getenv("EDITOR"); v != "" {
		return v
	}
	return "vi"
}

// SaveOcodeCommitMsgConfig persists the commit-message generation model and prompt.
func SaveOcodeCommitMsgConfig(model, prompt string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.CommitMsgModel = model
		cfg.CommitMsgPrompt = prompt
		return nil
	})
}

// SaveOcodeGitConfig persists the shared git behaviour block. Validation runs
// before taking the lock so an invalid request cannot rewrite an existing
// config file.
func SaveOcodeGitConfig(cfg GitConfig) error {
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Git = cfg
		return nil
	})
}

// SaveOcodeCompactConfig REPLACES the whole auto-compact block.
//
// It has no production caller and never had one after PUT
// /api/config/ocode/compact became a partial write: the Settings → Compact form
// POSTs its full block through SaveOcodeCompactConfigPatch, and because every
// key is present that is already an exact replace. This is now a TEST SEEDING
// helper only (internal/server/handler_config_test.go seedCompactOnDisk), so a
// production grep finding zero callers is expected rather than a regression.
// Prefer SaveOcodeCompactConfigPatch for anything new — including a full-block
// write, which needs no special API.
func SaveOcodeCompactConfig(cfg CompactConfig) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Compact = cfg
		return nil
	})
}

// SaveOcodeCompactConfigPatch merges the keys the patch carries onto the block
// read FRESH from disk inside the config file lock, and returns the merged
// result so the caller can refresh its in-memory copy from disk truth rather
// than from its own (possibly stale) guess.
//
// load-modify-write, for the same reason SaveAutoPermissionEnabled is: a
// control that owns one field must not clobber the fields another control owns,
// and merging on disk (not on a client-supplied snapshot) is also what keeps a
// second ocode process from losing this write to the first one's stale copy.
func SaveOcodeCompactConfigPatch(patch CompactConfigPatch) (CompactConfig, error) {
	var merged CompactConfig
	err := withOcodeConfigLock(func(c *OcodeConfig) error {
		merged = c.Compact
		patch.applyTo(&merged)
		c.Compact = merged
		return nil
	})
	if err != nil {
		return CompactConfig{}, err
	}
	return merged, nil
}

// SaveOcodeChatVerbosity persists the shared web/desktop presentation policy.
// Validation happens before taking the lock so an invalid request cannot
// rewrite an existing config file.
func SaveOcodeChatVerbosity(cfg ChatVerbosityConfig) error {
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.ChatVerbosity = cfg
		return nil
	})
}

// SaveOcodeAppearanceConfig persists the appearance selection (colour theme,
// icon theme, extra extension roots).
//
// Existence validation is deliberately NOT done here: resolving a `vscode:` id
// needs a filesystem scan and the disposition of the server, which owns the
// appearance service. The caller validates before saving, so an invalid
// selection can never reach this function from the HTTP surface.
func SaveOcodeAppearanceConfig(cfg AppearanceConfig) error {
	cfg = NormalizeAppearanceConfig(cfg)
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Appearance = cfg
		return nil
	})
}

// SaveOcodeAutoPermissionConfig persists the auto-approval block, preserving
// Model (owned exclusively by the /permissions model setter) from whatever
// is currently on disk.
func SaveOcodeAutoPermissionConfig(cfg AutoPermissionConfig) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		preservedModel := ""
		if c.Permissions.Auto != nil {
			preservedModel = c.Permissions.Auto.Model
		}
		cfg.Model = preservedModel
		c.Permissions.Auto = &cfg
		return nil
	})
}

// SaveOcodeContentGuardPermission replaces permissions.content_guard via
// load-modify-write. Allowed URLs are normalised with NormalizeAllowedHostList
// (same host/prefix rules as allowed_hosts). Entry validation lives in the agent
// package, which callers run before saving.
func SaveOcodeContentGuardPermission(cfg *PermissionContentGuardConfig) error {
	var stored *PermissionContentGuardConfig
	if cfg != nil {
		stored = &PermissionContentGuardConfig{AllowedURLs: NormalizeAllowedHostList(cfg.AllowedURLs)}
		if cfg.BrowserEnabled != nil {
			v := *cfg.BrowserEnabled
			stored.BrowserEnabled = &v
		}
	}
	return withOcodeConfigLock(func(o *OcodeConfig) error {
		o.Permissions.ContentGuard = stored
		return nil
	})
}

// AddOcodeContentGuardAllowedURL appends one normalised entry to
// permissions.content_guard.allowed_urls via load-modify-write. It appends
// instead of replacing, so a concurrent Settings edit to the same list is kept,
// and it skips a duplicate. The browser-enabled toggle and every other config
// key are left as they are on disk. Entry validation lives in the agent package,
// which callers run before saving.
func AddOcodeContentGuardAllowedURL(entry string) error {
	h := NormalizeAllowedHostList([]string{entry})
	if len(h) == 0 {
		return fmt.Errorf("invalid content guard allowed URL %q", entry)
	}
	url := h[0]
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cg := cfg.Permissions.ContentGuard
		if cg == nil {
			cg = &PermissionContentGuardConfig{}
			cfg.Permissions.ContentGuard = cg
		}
		for _, existing := range cg.AllowedURLs {
			if existing == url {
				return nil
			}
		}
		cg.AllowedURLs = NormalizeAllowedHostList(append(append([]string(nil), cg.AllowedURLs...), url))
		return nil
	})
}

// SaveOcodeAllowedHosts replaces permissions.allowed_hosts via load-modify-write.
// Entries are trimmed, normalised by NormalizeAllowedHostList (host lower-cased,
// path case kept), de-duplicated, empty entries dropped and the result sorted.
// Nothing else in the permissions block is touched. Entry validation (scheme,
// port, query, path cleaning) lives in the agent package, which callers run
// before saving.
func SaveOcodeAllowedHosts(hosts []string) error {
	normalised := NormalizeAllowedHostList(hosts)
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.Permissions.AllowedHosts = normalised
		return nil
	})
}

// NormalizeAllowedHostList trims, de-duplicates and sorts an allowed-hosts list,
// dropping empty entries. Only the host part of each entry (before the first
// "/") is lower-cased. A path prefix keeps its case, because URL paths are
// case-sensitive. It returns nil for an empty result. It is idempotent, so the
// server can reply with the same list the saver writes.
func NormalizeAllowedHostList(hosts []string) []string {
	seen := make(map[string]struct{}, len(hosts))
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		h = strings.TrimSpace(h)
		if i := strings.Index(h, "/"); i >= 0 {
			h = strings.ToLower(h[:i]) + h[i:]
		} else {
			h = strings.ToLower(h)
		}
		if h == "" {
			continue
		}
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		out = append(out, h)
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil
	}
	return out
}

// SaveOcodeDiscoveryConfig persists the discovery-based skill/MCP retrieval settings.
func SaveOcodeDiscoveryConfig(cfg DiscoveryConfig) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Discovery = cfg
		return nil
	})
}

// SaveOcodeTUIConfig persists the TUI theme/input/keybind settings.
func SaveOcodeTUIConfig(cfg TUIConfig) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.TUI = cfg
		return nil
	})
}

// SaveOcodeTUIShowSidebar persists only the sidebar-visibility default via
// load-modify-write, so a TUI toggle never clobbers other TUI fields a
// concurrent session (or an in-flight web settings PUT) may have changed.
func SaveOcodeTUIShowSidebar(show bool) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.TUI.ShowSidebar = &show
		return nil
	})
}

// SaveOcodeEditorConfig persists the editor/editor-mode/ide-mode settings.
func SaveOcodeEditorConfig(editor, editorMode, ideMode string) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Editor = editor
		c.EditorMode = editorMode
		c.IDEMode = ideMode
		return nil
	})
}

// SaveOcodeLimits persists the execution limits in one atomic lock-held write.
// It does not replace SaveMaxSteps/SaveMaxConcurrentAgents, which remain for
// the TUI commands that use them.
func SaveOcodeLimits(maxSteps, maxImageDim, maxConcurrentAgents, undoMaxAgeDelta, loopStuckThresholdMinutes int) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.MaxSteps = maxSteps
		c.MaxImageDim = maxImageDim
		c.MaxConcurrentAgents = maxConcurrentAgents
		c.UndoMaxAgeDelta = undoMaxAgeDelta
		// The Settings form always submits the current threshold, so 0 here
		// means the user explicitly turned the detector off.
		c.LoopStuckThresholdMinutes = loopStuckThresholdMinutes
		return nil
	})
}

// SaveOcodeBrowserConfig persists the embedded-browser settings in one atomic
// lock-held write. Quality is validated 1-100 before writing.
func SaveOcodeBrowserConfig(chromePath string, idleTimeoutMinutes, screencastQuality int) error {
	if screencastQuality < 0 || screencastQuality > 100 {
		return fmt.Errorf("browser.screencast_quality must be 1-100, got %d", screencastQuality)
	}
	if idleTimeoutMinutes < 0 {
		return fmt.Errorf("browser.idle_timeout_minutes must be >= 0, got %d", idleTimeoutMinutes)
	}
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		if chromePath != "" {
			c.Browser.ChromePath = chromePath
		}
		if idleTimeoutMinutes > 0 {
			c.Browser.IdleTimeoutMinutes = idleTimeoutMinutes
		}
		if screencastQuality > 0 {
			c.Browser.ScreencastQuality = screencastQuality
		}
		return nil
	})
}

// SaveOcodeHTRRemoteAutoStart persists browser.htr_remote_autostart in one
// atomic lock-held write.
func SaveOcodeHTRRemoteAutoStart(enabled bool) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Browser.HTRRemoteAutoStart = enabled
		return nil
	})
}

// SaveOcodeHTRConfig persists the HTR NControl companion settings in one
// atomic lock-held write. The optional runtimeOverrides are socket path and
// native-host name, in that order, and preserve backward compatibility for
// existing callers when omitted.
func SaveOcodeHTRConfig(enabled bool, extensionPath, cliPath string, port int, runtimeOverrides ...string) error {
	if port < 0 || port > 65535 {
		return fmt.Errorf("browser.htr_port must be 0-65535, got %d", port)
	}
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Browser.HTREnabled = enabled
		if extensionPath != "" {
			c.Browser.HTRExtensionPath = extensionPath
		}
		if cliPath != "" {
			c.Browser.HTRCliPath = cliPath
		}
		if port > 0 {
			c.Browser.HTRPort = port
		}
		if len(runtimeOverrides) > 0 && runtimeOverrides[0] != "" {
			c.Browser.HTRSocketPath = runtimeOverrides[0]
		}
		if len(runtimeOverrides) > 1 && runtimeOverrides[1] != "" {
			if !validHTRNativeHostName(runtimeOverrides[1]) {
				return fmt.Errorf("browser.htr_native_host_name must use the com.ocode.* namespace")
			}
			c.Browser.HTRNativeHostName = runtimeOverrides[1]
		}
		return nil
	})
}

// OcodeFeaturesUpdate is a partial update of the feature toggles. A nil
// field keeps the stored value, so a caller that does not know a toggle
// (an older client, or the /mem and /docs commands) cannot reset it.
type OcodeFeaturesUpdate struct {
	MemoryEnabled             *bool
	DocPromptEnabled          *bool
	SuggestedResponsesEnabled *bool
	CommunicationStyleEnabled *bool
	PreferenceMemoryEnabled   *bool
}

// OcodeFeatures is the set of feature toggles as persisted by SaveOcodeFeatures.
type OcodeFeatures struct {
	Memory             bool
	DocPrompt          bool
	SuggestedResponses bool
	CommunicationStyle bool
	PreferenceMemory   bool
}

// SaveOcodeFeatures persists the memory/doc-prompt/suggested-responses/
// communication-style feature toggles and returns the four resulting values.
//
// The four toggles share one endpoint and one saver on purpose: they are all
// "inject this into the agent's prompt / prompt-adjacent behaviour" switches
// that the web/desktop Settings form edits together. The merge happens inside
// withOcodeConfigLock against the on-disk values, so a nil field keeps whatever
// a concurrent writer stored, and the caller can mirror exactly what was
// persisted. It is a targeted load-modify-write (never a whole-snapshot save),
// so a concurrent writer cannot clobber unrelated keys.
func SaveOcodeFeatures(u OcodeFeaturesUpdate) (OcodeFeatures, error) {
	var out OcodeFeatures
	err := withOcodeConfigLock(func(c *OcodeConfig) error {
		if u.MemoryEnabled != nil {
			c.MemoryEnabled = *u.MemoryEnabled
		}
		if u.DocPromptEnabled != nil {
			c.DocPromptEnabled = *u.DocPromptEnabled
		}
		if u.SuggestedResponsesEnabled != nil {
			c.SuggestedResponsesEnabled = *u.SuggestedResponsesEnabled
		}
		if u.CommunicationStyleEnabled != nil {
			c.CommunicationStyleEnabled = *u.CommunicationStyleEnabled
		}
		if u.PreferenceMemoryEnabled != nil {
			c.PreferenceMemoryEnabled = *u.PreferenceMemoryEnabled
		}
		out = OcodeFeatures{
			Memory:             c.MemoryEnabled,
			DocPrompt:          c.DocPromptEnabled,
			SuggestedResponses: c.SuggestedResponsesEnabled,
			CommunicationStyle: c.CommunicationStyleEnabled,
			PreferenceMemory:   c.PreferenceMemoryEnabled,
		}
		return nil
	})
	if err != nil {
		return OcodeFeatures{}, err
	}
	return out, nil
}

// SaveAutoShareOnStart persists the auto-share-on-boot toggle.
//
// Targeted load-modify-write (via withOcodeConfigLock), never a whole-snapshot
// save: concurrent writers (TUI command, web Settings PUT) would otherwise
// clobber each other's unrelated keys.
func SaveAutoShareOnStart(enabled bool) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.AutoShareOnStart = enabled
		return nil
	})
}

// SaveMCPAccessEnabled persists the `ocode mcp serve` access toggle. Targeted
// load-modify-write under the config lock, so it never clobbers other keys.
func SaveMCPAccessEnabled(enabled bool) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.MCPAccessEnabled = enabled
		return nil
	})
}

// SaveMCPCloudEnabled persists the public cloud-connector relay opt-in.
func SaveMCPCloudEnabled(enabled bool) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.MCPCloudEnabled = enabled
		return nil
	})
}

// DefaultMCPLogRetentionDays is how many days the MCP traffic log keeps rows
// when mcp_log_retention_days is absent.
const DefaultMCPLogRetentionDays = 5

// normalizeMCPLogRetentionDays keeps the retention window at least one day. A
// stored value below 1 (hand-edited file) reads as the default, so the config
// never holds a window that would prune everything.
func normalizeMCPLogRetentionDays(days int) int {
	if days < 1 {
		return DefaultMCPLogRetentionDays
	}
	return days
}

// SaveMCPLogRetentionDays persists the MCP log retention window. It rejects a
// value below 1 rather than storing it. Targeted load-modify-write under the
// config lock, so it never clobbers other keys.
func SaveMCPLogRetentionDays(days int) error {
	if days < 1 {
		return fmt.Errorf("mcp_log_retention_days must be at least 1, got %d", days)
	}
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.MCPLogRetentionDays = days
		return nil
	})
}

// MCPLogRetentionDays reads the MCP log retention window fresh from
// ocodeconfig.json. An absent key means DefaultMCPLogRetentionDays. An
// unreadable config returns the error; callers decide the fallback.
func MCPLogRetentionDays() (int, error) {
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		return 0, err
	}
	cfg := defaultOcodeConfig()
	if err := loadOcodeConfigFile(path, &cfg); err != nil {
		return 0, err
	}
	return normalizeMCPLogRetentionDays(cfg.MCPLogRetentionDays), nil
}

// MCPCloudEnabled reports whether this machine opted into the cloud relay. It
// reads ocodeconfig.json fresh on every call. An absent file or key means
// disabled; an unreadable/unparseable config returns the error and callers
// must treat the relay as off (fail closed).
func MCPCloudEnabled() (bool, error) {
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		return false, err
	}
	cfg := defaultOcodeConfig()
	if err := loadOcodeConfigFile(path, &cfg); err != nil {
		return false, err
	}
	return cfg.MCPCloudEnabled, nil
}

// MCPAccessOffMessage is the refusal both enforcement points (`ocode mcp serve`
// and the server's peer tool host) return while the Settings toggle is off.
const MCPAccessOffMessage = "MCP access is turned off in ocode Settings"

// MCPAccessEnabled reports whether outside tools may reach this app through
// `ocode mcp serve` and the peer socket tool host. It reads the global
// ocodeconfig.json fresh on every call. An absent file or key means enabled.
// A file that cannot be read or parsed (including a non-boolean value) returns
// the error, and callers must refuse: this never reports enabled on error.
func MCPAccessEnabled() (bool, error) {
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		return false, err
	}
	cfg := defaultOcodeConfig()
	if err := loadOcodeConfigFile(path, &cfg); err != nil {
		return false, err
	}
	return cfg.MCPAccessEnabled, nil
}

// SaveOcodePluginsConfig persists the opt-in builtin tool gates.
func SaveOcodePluginsConfig(cfg PluginsConfig) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Plugins = cfg
		return nil
	})
}

// ErrLocalModelPortInUse marks a whole-map save that would drop a registered
// model whose port still accepts connections. The caller reports it as a
// conflict. The entry stays on disk.
var ErrLocalModelPortInUse = errors.New("local model port still in use")

// localModelPortDialTimeout bounds the liveness dial of a dropped model's port.
const localModelPortDialTimeout = 500 * time.Millisecond

// localModelPortAccepts reports whether something accepts TCP connections on
// port at loopback. It does not send a request, so a busy server that misses a
// health probe still counts.
func localModelPortAccepts(port int) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), localModelPortDialTimeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// SaveOcodeLocalModels replaces the registered local model set (the web PUT).
// A port the caller supplies is ignored: an id already on disk keeps its
// persisted port and a new id is assigned one. It returns the map as saved,
// ports included, so the caller can mirror exactly what is on disk.
//
// An id that is on disk but missing from models is dropped only if its port no
// longer accepts connections. Dropping it frees the port for the next new model,
// and a live server there would then be proxied to. Such a save fails with
// ErrLocalModelPortInUse and writes nothing.
func SaveOcodeLocalModels(models map[string]LocalModelConfig) (map[string]LocalModelConfig, error) {
	var saved map[string]LocalModelConfig
	err := withOcodeConfigLock(func(c *OcodeConfig) error {
		// Complete the on-disk ports first, so a legacy file's ids keep the
		// old scheme's ports when a new id is merged in.
		if err := assignLocalModelPorts(c.LocalModels); err != nil {
			return err
		}
		var dropped []string
		for id := range c.LocalModels {
			if _, kept := models[id]; !kept {
				dropped = append(dropped, id)
			}
		}
		sort.Strings(dropped)
		for _, id := range dropped {
			if port := c.LocalModels[id].Port; localModelPortAccepts(port) {
				return fmt.Errorf("%s: port %d still accepts connections, so it is not dropped; stop its server, then remove it: %w", id, port, ErrLocalModelPortInUse)
			}
		}
		next := make(map[string]LocalModelConfig, len(models))
		for id, lm := range models {
			lm.Port = c.LocalModels[id].Port
			next[id] = lm
		}
		if err := assignLocalModelPorts(next); err != nil {
			return err
		}
		c.LocalModels = next
		saved = next
		return nil
	})
	return saved, err
}

// ErrLocalModelNotRegistered marks SetLocalModelEnabled for an id that is not in
// the registered set. Callers map it to a client error; nothing is written.
var ErrLocalModelNotRegistered = errors.New("local model is not registered")

// SetLocalModelEnabled flips only the enabled flag of an existing registered
// model (the Models-view toggle, one id at a time). Every other field of that
// model, and every other model, is kept as it is on disk. It runs under
// withOcodeConfigLock, so a model another session registered since the
// caller's snapshot is not lost. Ports are completed first, as on every save,
// so the returned map matches what is on disk.
func SetLocalModelEnabled(modelID string, enabled bool) (map[string]LocalModelConfig, error) {
	var saved map[string]LocalModelConfig
	err := withOcodeConfigLock(func(c *OcodeConfig) error {
		if err := assignLocalModelPorts(c.LocalModels); err != nil {
			return err
		}
		lm, ok := c.LocalModels[modelID]
		if !ok {
			return fmt.Errorf("%w: %s", ErrLocalModelNotRegistered, modelID)
		}
		lm.Enabled = enabled
		c.LocalModels[modelID] = lm
		saved = make(map[string]LocalModelConfig, len(c.LocalModels))
		for id, m := range c.LocalModels {
			saved[id] = m
		}
		return nil
	})
	return saved, err
}

// LocalAPIConfig is the persisted settings of the local compatible-API gateway:
// an OpenAI- and Anthropic-compatible listener bound to 127.0.0.1 that routes
// to this machine's registered local models. The key is not stored here.
type LocalAPIConfig struct {
	Enabled   bool `json:"enabled"`
	Port      int  `json:"port"`
	MaxLoaded int  `json:"max_loaded"`
}

const (
	LocalAPIDefaultPort      = 11456
	LocalAPIDefaultMaxLoaded = 3
	LocalAPIMinPort          = 1024
	LocalAPIMaxPort          = 65535
	// LocalEmbedderPort mirrors discovery's localServerPortInt (config cannot
	// import discovery). The gateway must not take it.
	LocalEmbedderPort    = 11457
	LocalAPIMinMaxLoaded = 1
	LocalAPIMaxMaxLoaded = 16
)

// ErrLocalAPIInvalid marks settings that fail validation. Callers map it to a
// client error; any other error from the savers is a disk failure.
var ErrLocalAPIInvalid = errors.New("invalid local API settings")

func defaultLocalAPIConfig() LocalAPIConfig {
	return LocalAPIConfig{Port: LocalAPIDefaultPort, MaxLoaded: LocalAPIDefaultMaxLoaded}
}

// withDefaults fills a zero port or max_loaded, so a partial local_api block
// keeps the default for each field it leaves out.
func (c LocalAPIConfig) withDefaults() LocalAPIConfig {
	if c.Port == 0 {
		c.Port = LocalAPIDefaultPort
	}
	if c.MaxLoaded == 0 {
		c.MaxLoaded = LocalAPIDefaultMaxLoaded
	}
	return c
}

// Validate reports whether c may be saved.
func (c LocalAPIConfig) Validate() error {
	if c.Port < LocalAPIMinPort || c.Port > LocalAPIMaxPort {
		return fmt.Errorf("%w: port must be between %d and %d", ErrLocalAPIInvalid, LocalAPIMinPort, LocalAPIMaxPort)
	}
	// The gateway's liveness check is a bare TCP dial, so a gateway port that
	// a model server holds would make the gateway treat that server as its own.
	modelLast := LocalModelPortRangeStart + LocalModelPortRangeSize - 1
	if c.Port == LocalEmbedderPort || (c.Port >= LocalModelPortRangeStart && c.Port <= modelLast) {
		return fmt.Errorf("%w: port %d is reserved for local model servers (%d, or %d-%d)", ErrLocalAPIInvalid, c.Port, LocalEmbedderPort, LocalModelPortRangeStart, modelLast)
	}
	if c.MaxLoaded < LocalAPIMinMaxLoaded || c.MaxLoaded > LocalAPIMaxMaxLoaded {
		return fmt.Errorf("%w: max_loaded must be between %d and %d", ErrLocalAPIInvalid, LocalAPIMinMaxLoaded, LocalAPIMaxMaxLoaded)
	}
	return nil
}

// SaveLocalAPIConfig validates and persists the local API settings under the
// ocodeconfig lock (load-modify-write, so a concurrent session's keys survive).
func SaveLocalAPIConfig(cfg LocalAPIConfig) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.LocalAPI = cfg
		return nil
	})
}

// LoadLocalAPIConfig returns the local API settings loaded FRESH from disk,
// with the defaults filled in for any field the file omits.
func LoadLocalAPIConfig() (LocalAPIConfig, error) {
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		return LocalAPIConfig{}, err
	}
	return cfg.LocalAPI, nil
}

// SaveOcodeAdvisorConfig persists the whole advisor block (provider, model,
// claude_code, checkpoints). Callers that only want to change the model
// should keep using SaveAdvisorModel; this replaces the entire block.
func SaveOcodeAdvisorConfig(cfg AdvisorConfig) error {
	return withOcodeConfigLock(func(c *OcodeConfig) error {
		c.Advisor = cfg
		return nil
	})
}
