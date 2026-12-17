package server

import "sync"

// TUIStatus is a consolidated snapshot of the TUI's live state, exposed to the
// web UI so the browser can mirror the TUI's status bar (model, advisor, IDE,
// session title, cwd, context usage, spending, modified files, LSP servers,
// extra allowed paths). It is the payload of:
//   - the "status" SSE event pushed from TUI -> web on every change, and
//   - GET /api/tui-status for initial page loads.
type TUIStatus struct {
	// Main chat model (provider/model).
	MainModel string `json:"main_model,omitempty"`
	// Extended-thinking token budget for the main model (0 = off). Mirrors the
	// TUI's ctrl+d / /effort reasoning level so the web sidebar can display and
	// change it. Not omitempty: 0 is the meaningful "off" level.
	ThinkingBudget int `json:"thinking_budget"`
	// Agent mode (CODE/PLAN) uppercased, mirroring the TUI sidebar badge.
	Mode string `json:"mode,omitempty"`
	// Effective LLM temperature for the main model, mirroring the TUI sidebar.
	Temperature float64 `json:"temperature,omitempty"`
	// Permission mode (normal/yolo/locked/sandbox) mirroring the TUI sidebar.
	PermissionMode string `json:"permission_mode,omitempty"`
	// Whether the current OS has a real sandbox backend (darwin/linux).
	PermissionSandboxSupported bool `json:"permission_sandbox_supported"`
	// Effective sandbox behavior: "confined", "degraded_normal" (unsupported
	// OS), or the plain mode name — so the web can surface the Windows degrade.
	PermissionEffectiveBehavior string `json:"permission_effective_behavior,omitempty"`
	// Whether the LLM auto-permission judge is enabled.
	PermissionAutoAllow bool `json:"permission_auto_allow"`
	// Auto-permission model name (provider/model) for the LLM judge.
	PermissionModel string `json:"permission_model,omitempty"`
	// Small model name + runtime on/off (the web should mirror both).
	SmallModel   string `json:"small_model,omitempty"`
	SmallModelOn bool   `json:"small_model_enabled"`
	// Advisor model + runtime on/off. Model and trigger set are PER SESSION:
	// buildStatusSnapshot seeds the process-wide default and every
	// session-tagged snapshot overwrites it with applySessionAdvisorFields, so a
	// per-chat pick never leaks into another chat's sidebar.
	AdvisorModel       string   `json:"advisor_model,omitempty"`
	AdvisorCheckpoints []string `json:"advisor_checkpoints,omitempty"`
	AdvisorEnabled     bool     `json:"advisor_enabled"`
	// Recap model name + runtime on/off.
	RecapModel   string `json:"recap_model,omitempty"`
	RecapModelOn bool   `json:"recap_model_enabled"`
	// Explorer agent model (explore/scout) + on/off. Falls back to the small
	// model, then the main model, when off or unset.
	ExplorerModel   string `json:"explorer_model,omitempty"`
	ExplorerModelOn bool   `json:"explorer_model_enabled"`
	// Context agent model (context/doc-sync) + on/off. Falls back to the small
	// model, then the main model, when off or unset.
	ContextAgentModel   string `json:"context_agent_model,omitempty"`
	ContextAgentModelOn bool   `json:"context_agent_model_enabled"`
	// Auto-continue: runtime on/off gate + optional judge model. Mirrors the
	// TUI's autocont sidebar row ("autocont: ●on/○off <model>") so the web
	// sidebar can render and toggle the same control. AutoContinueOn has no
	// omitempty: false is the meaningful default.
	AutoContinueModel string `json:"auto_continue_model,omitempty"`
	AutoContinueOn    bool   `json:"auto_continue_enabled"`
	// StopReason explains why the session's most recent turn ended when it is
	// not simply running or finished ("", omitted = unknown/not recorded — e.g.
	// after a server restart, which never persists it). Per-session snapshots
	// stamp it at turn end from the registry entry; see
	// SessionManager.setStopReason for the vocabulary.
	StopReason string `json:"stop_reason,omitempty"`
	// OCR tool model + runtime on/off.
	OcrBackend string `json:"ocr_backend,omitempty"`
	OcrModel   string `json:"ocr_model,omitempty"`
	OcrEnabled bool   `json:"ocr_enabled"`
	// Image generation tool: enabled state + selected provider/model.
	ImageGenEnabled  bool   `json:"image_gen_enabled"`
	ImageGenProvider string `json:"image_gen_provider,omitempty"`
	ImageGenModel    string `json:"image_gen_model,omitempty"`
	// Video and audio generation tools: enabled state + selected model.
	VideoGenEnabled bool   `json:"video_gen_enabled"`
	VideoGenModel   string `json:"video_gen_model,omitempty"`
	AudioGenEnabled bool   `json:"audio_gen_enabled"`
	AudioGenModel   string `json:"audio_gen_model,omitempty"`
	// IDE integration: mode is "off" | "claude" | ...; status is a short
	// human-readable string for the status bar.
	IDEMode   string `json:"ide_mode,omitempty"`
	IDEStatus string `json:"ide_status,omitempty"`
	// Subagent model currently active in the latest turn (empty when none).
	SubagentModel string `json:"subagent_model,omitempty"`
	// Agent activity — mirrors the TUI's activity row so the web status bar can
	// show what the agent is doing right now (LLM call running, in-flight
	// tools, live sub-agents). All empty when idle.
	LLMRunning   bool                 `json:"llm_running,omitempty"`
	ActiveTools  []ToolActivityStatus `json:"active_tools,omitempty"`
	ActiveAgents []string             `json:"active_agents,omitempty"`
	// Session identity / metadata.
	SessionID    string `json:"session_id,omitempty"`
	SessionTitle string `json:"session_title,omitempty"`
	CWD          string `json:"cwd,omitempty"`
	// ActiveCwd is the chat's working folder when it is a subfolder of CWD (the
	// project root). Empty at the root. See PUT /api/sessions/{id}/cwd.
	ActiveCwd string `json:"active_cwd,omitempty"`
	// Context window usage.
	ContextCurrentTokens int    `json:"context_current_tokens,omitempty"`
	ContextMaxTokens     int    `json:"context_max_tokens,omitempty"`
	ContextModel         string `json:"context_model,omitempty"`
	// Spending (USD) accumulated for THIS session (main turn + side paths like
	// advisor/compaction/title). In the TUI it mirrors sidebarTelemetry.spend;
	// on the server it comes from the per-session accumulator or the session's
	// persisted "spend" metadata. 0 means unknown and is omitted, letting the
	// web fall back to the process-wide daily total (GET /api/spending).
	SpendingUSD  float64 `json:"spending_usd,omitempty"`
	InputTokens  int64   `json:"input_tokens,omitempty"`
	OutputTokens int64   `json:"output_tokens,omitempty"`
	CachedTokens int64   `json:"cached_tokens,omitempty"`
	TotalTokens  int64   `json:"total_tokens,omitempty"`
	// Files modified in the session (path, status). Status is the single-char
	// git status code (M/A/D/??/U etc.) when available, otherwise "".
	ModifiedFiles []FileStatus `json:"modified_files,omitempty"`
	// LSP servers currently active.
	LSPServers []LSPStatus `json:"lsp_servers,omitempty"`
	// Extra paths pre-authorized by the user (so the model knows about them
	// during permission checks; mirrored to the web for visibility).
	ExtraAllowedPaths []string `json:"extra_allowed_paths,omitempty"`
	// ModelPrompt mirrors the TUI's "◆ Model prompt" chrome row: which
	// model-specific custom prompt (.OCODE.md or embedded fallback) and which
	// force-injected Kaizen tuning directives are active for the current model.
	// Nil when the model has neither — UIs render nothing then. The prompt
	// CONTENT is intentionally not included (only its token estimate) so the
	// status payload stays small on every push.
	ModelPrompt *ModelPromptInfo `json:"model_prompt,omitempty"`
	// Turn timing — lets the web show elapsed for the current input.
	// TurnStartedAt is RFC3339Nano when a turn is active, empty otherwise.
	// TurnElapsedMs is the live elapsed for a running turn in milliseconds
	// (server-computed so wall-clock skew doesn't matter). TurnEndedAt /
	// TurnTookMs mirror the TUI's "done at · took" banner for the last turn.
	TurnStartedAt string `json:"turn_started_at,omitempty"`
	TurnElapsedMs int64  `json:"turn_elapsed_ms,omitempty"`
	TurnEndedAt   string `json:"turn_ended_at,omitempty"`
	TurnTookMs    int64  `json:"turn_took_ms,omitempty"`
	// SessionCreatedAt is RFC3339Nano for the session's creation time, so the
	// web can show entire-session elapsed without an extra fetch.
	SessionCreatedAt string `json:"session_created_at,omitempty"`
	// Last update time (server clock, RFC3339Nano). Lets the web show staleness.
	UpdatedAt string `json:"updated_at,omitempty"`
}

// ModelPromptInfo is the payload for TUIStatus.ModelPrompt: the matched
// model-specific prompt source plus the admitted Kaizen directives.
type ModelPromptInfo struct {
	// "file" (on-disk {model}.OCODE.md) | "embedded" (bundled fallback) | "".
	Kind string `json:"kind,omitempty"`
	// Absolute file path (kind "file") or embedded filename (kind "embedded").
	Path string `json:"path,omitempty"`
	// Estimated token count of the prompt content (len/4, same as the TUI).
	Tokens int `json:"tokens,omitempty"`
	// Admitted Kaizen tuning directives that carry a force-injected digest.
	Kaizen []KaizenDirectiveInfo `json:"kaizen,omitempty"`
	// Always-on project briefing loaded into the prompt, relative to the project
	// root ("CLAUDE.md" or "AGENTS.md"). Display-only; empty when none is loaded.
	BriefingFile string `json:"briefing_file,omitempty"`
}

// KaizenDirectiveInfo names one force-injected Kaizen tuning directive for the
// status row ("conduct-tuning-deepseek-v4-flash → deepseek-v4-flash (conduct)").
type KaizenDirectiveInfo struct {
	Name     string `json:"name"`
	TunedFor string `json:"tuned_for"`
	Stack    string `json:"stack,omitempty"`
}

// FileStatus is one entry in TUIStatus.ModifiedFiles.
type FileStatus struct {
	Path   string `json:"path"`
	Status string `json:"status,omitempty"`
}

// ToolActivityStatus is one in-flight tool call, mirroring agent.ToolActivity
// in a JSON-friendly form for the web status bar. StartedAt is RFC3339 on the
// server clock; the web renders it as a local time/elapsed label.
type ToolActivityStatus struct {
	Name      string `json:"name"`
	StartedAt string `json:"started_at,omitempty"`
}

// AgentActivityEvent is the payload of the session-scoped `agent_activity`
// event: the agent-loop activity fields of TUIStatus and nothing else.
//
// It exists because the web's SET_TUI_STATUS replaces the whole snapshot, so a
// PARTIAL `status` payload would blank model/context/spend. The TUI avoids the
// problem by re-broadcasting a complete snapshot on every activity change;
// headless web/desktop has no TUI to do that, so it sends this merged-into-
// place event instead and the client merges these three fields.
//
// The field names deliberately match TUIStatus so StatusBar's existing
// renderer (runningStatusParts) works unchanged against either source.
type AgentActivityEvent struct {
	SessionID    string               `json:"session_id"`
	LLMRunning   bool                 `json:"llm_running,omitzero"`
	ActiveTools  []ToolActivityStatus `json:"active_tools,omitempty"`
	ActiveAgents []string             `json:"active_agents,omitempty"`
}

// TodoUpdatedItem is one todo line as published on the todo_updated event:
// the same shape the Pulse rows carry.
type TodoUpdatedItem = PulseTodoItem

// TodoUpdatedEvent carries a session's todo plan after any plan write
// changed it. It exists because a cross-project dashboard watches sessions it
// has no tab open for, and re-reading every project's todo file on a poll is
// both slow and stale-prone; this pushes the authoritative post-write state.
//
// It is deliberately NOT in liveFrameEvents: a todo plan is a momentary reading
// like agent_activity, so replaying a buffered copy into a mid-turn reload
// would show a plan the session has already moved past. Clients that miss it
// recover on their next /api/pulse fetch.
type TodoUpdatedEvent struct {
	SessionID string            `json:"session_id"`
	Revision  int               `json:"revision"` // plan file revision; receivers drop a frame older than the one they hold
	Done      int               `json:"done"`
	Total     int               `json:"total"`
	Current   string            `json:"current"`
	Items     []TodoUpdatedItem `json:"items"`
}

// LSPStatus mirrors lsp.ServerStatus plus a coarse lifecycle state the web can
// render without knowing LSP internals.
type LSPStatus struct {
	Cmd    string `json:"cmd"`
	LangID string `json:"lang_id,omitempty"`
	Root   string `json:"root,omitempty"`
	State  string `json:"state"` // "running" | "starting" | "failed"
	Detail string `json:"detail,omitempty"`
	// Aggregated diagnostic counts across the project, attributed to the
	// owning server by its binary name.
	DiagnosticsErrors   int `json:"diagnostics_errors"`
	DiagnosticsWarnings int `json:"diagnostics_warnings"`
}

// tuiStatusStore is a thread-safe holder for the latest snapshot. It is set
// on the RCBridge so the SSE path and the REST handler see the same value.
type tuiStatusStore struct {
	mu   sync.RWMutex
	snap TUIStatus
}

// Snapshot returns the most recent TUI status. Safe for concurrent callers.
func (s *tuiStatusStore) Snapshot() TUIStatus {
	if s == nil {
		return TUIStatus{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snap
}

// Set replaces the stored snapshot. The TUI calls this whenever a tracked
// field changes (debounced 250ms). It also fires the SSE `status` event so
// connected browsers refresh their status bar live.
func (s *tuiStatusStore) Set(snap TUIStatus, bridge *RCBridge) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.snap = snap
	s.mu.Unlock()
	if bridge != nil {
		bridge.Broadcast(SSEEvent{Event: "status", Data: snap})
	}
}
