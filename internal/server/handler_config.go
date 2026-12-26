package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/browse/cdp"
	"github.com/u007/ocode/internal/computer"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/discovery"
	"github.com/u007/ocode/internal/network"
	"github.com/u007/ocode/internal/ocr"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/remote"
	"github.com/u007/ocode/internal/tool"
)

// officeAddinPresets returns the Office add-in permission presets for this
// server's platform. The seam lives on the Handler (see Handler.officeAddinPaths)
// so a test can pin the list on every host OS without mutating a package var.
func (h *Handler) officeAddinPresets() []paths.OfficeAddinPath {
	if h.officeAddinPaths != nil {
		return h.officeAddinPaths()
	}
	return paths.OfficeAddinPaths()
}

func (h *Handler) HandleGetModel(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	model := ""
	if h.cfg != nil {
		model = h.cfg.Model
	}
	h.mu.Unlock()
	// context_max_tokens lets the web sidebar preinit its Context gauge
	// before any session (and its TUIStatus snapshot) exists.
	writeJSON(w, http.StatusOK, map[string]any{
		"model":              model,
		"context_max_tokens": int(agent.ModelWindow(model)),
	})
}

func (h *Handler) HandleSetModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string `json:"model"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// A model id without a "provider/model" (or "provider:model") separator
	// cannot be resolved back to a provider by agent.NewClient. Persisting it
	// as last_model makes every later start/resume bootstrap fail with a
	// misleading "no API key" refusal (observed 2026-08-23 with a bare
	// "gpt-4o-mini"). Reject it here instead of poisoning persisted state.
	if !strings.Contains(req.Model, "/") && !strings.Contains(req.Model, ":") {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("model %q has no provider prefix; use a \"provider/model\" id", req.Model))
		return
	}
	// Same refusal as HandleSetSessionModel: a stopped local model cannot
	// serve the next agent and the web has no warm step.
	if refusedModelNotRunning(w, req.Model) {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.cfg == nil {
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	h.cfg.Model = req.Model
	if err := config.SaveLastModel(req.Model); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Mirror the TUI's finishModelSwitch: record the pick in the shared
	// recent-models list so the web/desktop model selector's "Recently Used"
	// section stays in sync with the TUI.
	if strings.Contains(req.Model, "/") {
		if err := config.SaveRecentModel(req.Model); err != nil {
			log.Printf("save recent model: %v", err)
		}
	}
	// Push a fresh status snapshot so connected web clients (status bar,
	// sidebar) reflect the new model immediately instead of showing the
	// mount-time/last-TUI value until the next turn.
	h.pushStatusSnapshot()
	writeJSON(w, http.StatusOK, map[string]string{"model": req.Model})
}

// thinkingBudgetLevelInfo returns the canonical level list for the thinking
// budget API payload. Each entry pairs the level label with its token budget.
func thinkingBudgetLevelInfo() []map[string]any {
	info := make([]map[string]any, 0, len(config.ThinkingBudgetLevels))
	for i, budget := range config.ThinkingBudgetLevels {
		info = append(info, map[string]any{"level": config.ThinkingBudgetLabels[i], "budget": budget})
	}
	return info
}

// HandleGetThinkingBudget returns the current extended-thinking budget (0 =
// off) plus the canonical level list, so the web sidebar can display the
// reasoning level and render a switch with the same options as the TUI's
// /effort command.
func (h *Handler) HandleGetThinkingBudget(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	budget := 0
	if h.cfg != nil {
		budget = h.cfg.ThinkingBudget
	}
	// When a TUI is attached it owns the live reasoning level; prefer its
	// snapshot so the web mirrors what the user last set with ctrl+d /effort.
	if rc := h.rc; rc != nil {
		if live := rc.TUIStatus(); live.MainModel != "" {
			budget = live.ThinkingBudget
		}
	}
	h.mu.Unlock()
	level := config.ThinkingBudgetLabels[config.ThinkingLevelIndexForBudget(budget)]
	writeJSON(w, http.StatusOK, map[string]any{
		"budget": budget,
		"level":  level,
		"levels": thinkingBudgetLevelInfo(),
	})
}

// HandleSetThinkingBudget sets the extended-thinking budget for the main
// model. Accepts either {"level": "med"} or {"budget": 8000}; the budget must
// be one of the canonical config.ThinkingBudgetLevels values. It persists the
// choice (config.SaveLastThinkingBudget) and pushes a fresh status snapshot so
// the web sidebar/status bar update immediately. This is the process-wide
// DEFAULT: a session with its own override (HandleSetSessionThinkingBudget,
// metadata key thinking_budget) keeps it. Sessions without an override pick
// the new default up on their next turn via reconcileProfileAgent. When a
// TUI is bridged the running TUI keeps its own level until the user changes
// it there (see docs/architecture/sidebar-tui-parity-gaps.md).
func (h *Handler) HandleSetThinkingBudget(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Level  string `json:"level"`
		Budget *int   `json:"budget"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.Level == "" && req.Budget == nil {
		writeError(w, http.StatusBadRequest, `one of "level" or "budget" is required`)
		return
	}
	if req.Level != "" && req.Budget != nil {
		writeError(w, http.StatusBadRequest, `provide either "level" or "budget", not both`)
		return
	}

	budget := -1
	if req.Budget != nil {
		budget = *req.Budget
	}
	if req.Level != "" {
		level := strings.ToLower(strings.TrimSpace(req.Level))
		found := false
		for i, lvl := range config.ThinkingBudgetLabels {
			if lvl == level {
				budget = config.ThinkingBudgetLevels[i]
				found = true
				break
			}
		}
		if !found {
			writeError(w, http.StatusBadRequest, "unknown level, use one of: off, low, med, high, xhigh, max")
			return
		}
	}

	idx := config.ThinkingLevelIndexForBudget(budget)
	if config.ThinkingBudgetLevels[idx] != budget {
		writeError(w, http.StatusBadRequest, "budget must be one of: 0, 1024, 8000, 16000, 32000, 65536")
		return
	}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	h.cfg.ThinkingBudget = budget
	h.mu.Unlock()

	if err := config.SaveLastThinkingBudget(budget); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.pushStatusSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"budget": budget,
		"level":  config.ThinkingBudgetLabels[idx],
		"levels": thinkingBudgetLevelInfo(),
	})
}

func (h *Handler) HandleGetSmallModel(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	current := ""
	enabled := false
	if h.cfg != nil {
		current = h.cfg.Ocode.SmallModel
		enabled = h.cfg.Ocode.SmallModelEnabled
	}
	// When the TUI is attached, prefer the TUI's live runtime flag — the web
	// status bar should mirror what the user just toggled in the TUI, not the
	// persisted config value.
	if rc := h.rc; rc != nil {
		if live := rc.TUIStatus(); live.SmallModelOn || live.SmallModel != "" {
			if live.SmallModel != "" {
				current = live.SmallModel
			}
			enabled = live.SmallModelOn
		}
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":    current,
		"enabled":  enabled,
		"priority": agent.SmallModelPriority,
	})
}

// HandleSetSmallModel sets the small model and/or flips the runtime on/off
// gate. Both fields are persisted to config (mirroring the TUI's small-model
// sidebar toggle, which calls config.SaveSmallModelEnabled). Either field may
// be provided on its own: {"model": "..."} (or "auto" to clear) sets the model
// without touching the gate; {"enabled": bool} toggles the gate without
// changing the model.
func (h *Handler) HandleSetSmallModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model   string `json:"model"`
		Enabled *bool  `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.Model == "" && req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "model or enabled is required")
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.cfg == nil {
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}

	if req.Enabled != nil {
		h.cfg.Ocode.SmallModelEnabled = *req.Enabled
		if err := config.SaveSmallModelEnabled(*req.Enabled); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		// Live application — same bridged-TUI-agent reasoning as in
		// HandleSetPermissionModel: small-model consumers read the agent's
		// own config/override per use, not this handler's h.cfg.
		if h.rc != nil {
			if ag := h.rc.Agent(); ag != nil {
				ag.SetSmallModelRuntimeEnabled(*req.Enabled)
			}
		}
		for _, as := range h.agents {
			if as != nil && as.agent != nil {
				as.agent.SetSmallModelRuntimeEnabled(*req.Enabled)
			}
		}
	}

	if req.Model != "" {
		if req.Model == "auto" {
			h.cfg.Ocode.SmallModel = ""
			resolved := agent.ResolveSmallModel(h.cfg)
			if err := config.SaveSmallModel(resolved); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			h.cfg.Ocode.SmallModel = resolved
			applySmallModelName := func(ag *agent.Agent) { ag.SetSmallModelRuntimeModel(resolved) }
			if h.rc != nil {
				if ag := h.rc.Agent(); ag != nil {
					applySmallModelName(ag)
				}
			}
			for _, as := range h.agents {
				if as != nil && as.agent != nil {
					applySmallModelName(as.agent)
				}
			}
			h.pushStatusSnapshot()
			writeJSON(w, http.StatusOK, map[string]any{
				"model":   resolved,
				"enabled": h.cfg.Ocode.SmallModelEnabled,
				"source":  "auto",
			})
			return
		}

		if err := config.SaveSmallModel(req.Model); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		h.cfg.Ocode.SmallModel = req.Model
		applySmallModelName := func(ag *agent.Agent) { ag.SetSmallModelRuntimeModel(req.Model) }
		if h.rc != nil {
			if ag := h.rc.Agent(); ag != nil {
				applySmallModelName(ag)
			}
		}
		for _, as := range h.agents {
			if as != nil && as.agent != nil {
				applySmallModelName(as.agent)
			}
		}
	}

	// Push a fresh status snapshot so the web's status bar / sidebar reflect
	// the new small model + gate immediately (headless: SSE broadcast; RC
	// bridge: merged into the TUI's snapshot).
	h.pushStatusSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   h.cfg.Ocode.SmallModel,
		"enabled": h.cfg.Ocode.SmallModelEnabled,
		"source":  "manual",
	})
}

// HandleGetPermissionModel reports the auto-permission LLM judge model and
// whether it is enabled. Prefers the live TUI snapshot when a bridge is
// attached, mirroring HandleGetSmallModel's live-override behavior.
func (h *Handler) HandleGetPermissionModel(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	current := ""
	enabled := false
	if h.cfg != nil && h.cfg.Ocode.Permissions.Auto != nil {
		current = h.cfg.Ocode.Permissions.Auto.Model
		enabled = h.cfg.Ocode.Permissions.Auto.Enabled
	}
	if rc := h.rc; rc != nil {
		live := rc.TUIStatus()
		if live.UpdatedAt != "" {
			if live.PermissionModel != "" {
				current = live.PermissionModel
			}
			enabled = live.PermissionAutoAllow
		} else if live.PermissionModel != "" {
			current = live.PermissionModel
		}
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   current,
		"enabled": enabled,
	})
}

// HandleSetPermissionModel sets the auto-permission model and/or its enabled
// gate. Either field may be provided on its own. Model persistence goes
// through SavePermissionModel (exclusive owner of the Model field); enabled
// goes through SaveAutoPermissionEnabled.
func (h *Handler) HandleSetPermissionModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model   *string `json:"model"`
		Enabled *bool   `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	if req.Model == nil && req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "model or enabled is required")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cfg == nil {
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	if req.Enabled != nil {
		if err := config.SaveAutoPermissionEnabled(*req.Enabled); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if h.cfg.Ocode.Permissions.Auto == nil {
			h.cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{}
		}
		h.cfg.Ocode.Permissions.Auto.Enabled = *req.Enabled
		// Apply to live agents so the change takes effect immediately: the
		// gate is read from the PermissionManager at every tool call
		// (agent.go handleToolCallWithContext), and a bridged TUI agent holds
		// its own config snapshot that handler-side writes never reach.
		// SetAutoPermissionEnabled stores the flag as given; no mode change touches it. Mirrors
		// HandleSetAdvisorEnabled's runtime-application pattern.
		applyEnabled := func(ag *agent.Agent) {
			if pm := ag.Permissions(); pm != nil {
				pm.SetAutoPermissionEnabled(*req.Enabled)
			}
		}
		if h.rc != nil {
			if ag := h.rc.Agent(); ag != nil {
				applyEnabled(ag)
			}
		}
		for _, as := range h.agents {
			if as != nil && as.agent != nil {
				applyEnabled(as.agent)
			}
		}
	}
	if req.Model != nil {
		model := *req.Model
		if model == "auto" {
			model = ""
		}
		if err := config.SavePermissionModel(model); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if h.cfg.Ocode.Permissions.Auto == nil {
			h.cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{}
		}
		h.cfg.Ocode.Permissions.Auto.Model = model
		// Same live-application rationale as Enabled above: the judge model
		// resolves per consult; an empty model means explicitly cleared this
		// session (falls back to the default judge: typesafe/jev-1.16.0 when
		// TypeSafe is connected, else the small model) rather than "keep whatever
		// the stale snapshot says".
		applyModel := func(ag *agent.Agent) {
			ag.SetAutoPermissionModel(model)
		}
		if h.rc != nil {
			if ag := h.rc.Agent(); ag != nil {
				applyModel(ag)
			}
		}
		for _, as := range h.agents {
			if as != nil && as.agent != nil {
				applyModel(as.agent)
			}
		}
	}
	h.pushStatusSnapshot()
	current := ""
	enabled := false
	if h.cfg.Ocode.Permissions.Auto != nil {
		current = h.cfg.Ocode.Permissions.Auto.Model
		enabled = h.cfg.Ocode.Permissions.Auto.Enabled
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   current,
		"enabled": enabled,
	})
}

// HandleGetAdvisor reports the advisor's model, backend and trigger set. With
// ?session_id=<id> it reports THAT CHAT's own pinned values (pinned from the
// process-wide default on first use), so the per-chat picker and sidebar show
// what the chat will actually use. Without a session_id it reports the
// process-wide default that seeds NEW chats.
func (h *Handler) HandleGetAdvisor(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if sessionID != "" {
		if h.sessionProjectRoot(sessionID) == "" {
			writeError(w, http.StatusNotFound, "session not found")
			return
		}
		cfg := h.pinSessionAdvisorConfig(sessionID)
		writeJSON(w, http.StatusOK, advisorConfigResponse(cfg, h.effectiveSessionAdvisorEnabled(sessionID, h.processAdvisorEnabled())))
		return
	}
	h.mu.Lock()
	cfg := config.AdvisorConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.Advisor
	}
	h.mu.Unlock()
	if cfg.Checkpoints == nil {
		cfg.Checkpoints = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":     cfg.Enabled,
		"provider":    cfg.Provider,
		"model":       cfg.Model,
		"claude_code": cfg.ClaudeCode,
		"checkpoints": cfg.Checkpoints,
	})
}

// advisorConfigResponse renders a resolved per-session advisor config in the
// wire shape the web already consumes. The qualified model is split back into
// provider/model so the Settings form keeps working unchanged.
func advisorConfigResponse(cfg agent.AdvisorConfig, enabled bool) map[string]any {
	provider, model := config.SplitProviderModel(cfg.Model)
	if cfg.Checkpoints == nil {
		cfg.Checkpoints = []string{}
	}
	return map[string]any{
		"enabled":     enabled,
		"provider":    provider,
		"model":       model,
		"claude_code": cfg.ClaudeCode,
		"checkpoints": cfg.Checkpoints,
	}
}

// HandleSetAdvisor changes the advisor's model, backend and trigger set. With a
// session_id it is scoped to that ONE chat: the value is pinned in that
// session's transcript metadata and applied to its live agent, and no other
// session and no global config file is touched. Without a session_id it keeps
// the original process-wide behavior — that value is the DEFAULT NEW CHATS
// START WITH, not a value pushed onto existing chats.
func (h *Handler) HandleSetAdvisor(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Provider    *string  `json:"provider"`
		Model       *string  `json:"model"`
		ClaudeCode  *bool    `json:"claude_code"`
		Checkpoints []string `json:"checkpoints"`
		SessionID   string   `json:"session_id"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Model == nil && req.Provider == nil && req.ClaudeCode == nil && req.Checkpoints == nil {
		writeError(w, http.StatusBadRequest, "no advisor fields provided")
		return
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" {
		sessionID = strings.TrimSpace(r.URL.Query().Get("session_id"))
	}

	// Per-session: merge onto THAT session's own config so a partial PUT (the
	// web sends model only, or checkpoints only) cannot clear its other fields.
	if sessionID != "" {
		// A typo would otherwise persist an orphan pin that can never take
		// effect; require the session to resolve.
		if h.sessionProjectRoot(sessionID) == "" {
			writeError(w, http.StatusNotFound, "session not found")
			return
		}
		cur := h.pinSessionAdvisorConfig(sessionID)
		qualified := cur.Model
		provider, model := config.SplitProviderModel(qualified)
		if req.Provider != nil {
			provider = *req.Provider
			cur.ClaudeCode = (*req.Provider == "claude-code")
		}
		if req.Model != nil {
			model = *req.Model
		}
		if req.ClaudeCode != nil {
			cur.ClaudeCode = *req.ClaudeCode
		}
		if req.Checkpoints != nil {
			cur.Checkpoints = req.Checkpoints
		}
		cur.Model = (config.AdvisorConfig{Provider: provider, Model: model}).QualifiedModel()
		if err := h.applySessionAdvisorConfig(sessionID, cur); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		// Session-tagged push: only the requesting chat re-renders.
		h.pushSessionStatusSnapshot(sessionID)
		writeJSON(w, http.StatusOK, advisorConfigResponse(cur, h.effectiveSessionAdvisorEnabled(sessionID, h.processAdvisorEnabled())))
		return
	}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	// Merge onto the current block so a partial PUT (e.g. web's
	// {"model":"..."} only) cannot clear the other fields.
	cur := h.cfg.Ocode.Advisor
	if req.Provider != nil {
		cur.Provider = *req.Provider
		// Provider change also toggles the Claude Code backend by convention.
		cur.ClaudeCode = (*req.Provider == "claude-code")
	}
	if req.Model != nil {
		cur.Model = *req.Model
	}
	if req.ClaudeCode != nil {
		cur.ClaudeCode = *req.ClaudeCode
	}
	if req.Checkpoints != nil {
		cur.Checkpoints = req.Checkpoints
	}
	if err := config.SaveOcodeAdvisorConfig(cur); err != nil {
		h.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.cfg.Ocode.Advisor = cur
	h.pushStatusSnapshot()
	h.mu.Unlock()

	if cur.Checkpoints == nil {
		cur.Checkpoints = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":     cur.Enabled,
		"provider":    cur.Provider,
		"model":       cur.Model,
		"claude_code": cur.ClaudeCode,
		"checkpoints": cur.Checkpoints,
	})
}

// HandleGetAdvisorEnabled reports whether the advisor tool is currently
// exposed. With ?session_id=<id> it reports that chat session's effective gate
// (live agent → persisted per-session override → process default); without it,
// the process-wide default. The per-session value is a runtime, session-lifetime
// toggle backed by the session's transcript metadata — it is NOT read from or
// written to config.
func (h *Handler) HandleGetAdvisorEnabled(w http.ResponseWriter, r *http.Request) {
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	// h.rc and h.rc.Agent() are read under h.mu (and the effective resolver
	// below must be called with no handler lock held — it re-takes h.mu).
	h.mu.Lock()
	enabled := h.advisorEnabled
	if h.rc != nil {
		if ag := h.rc.Agent(); ag != nil {
			enabled = ag.AdvisorEnabled()
		}
	}
	h.mu.Unlock()
	if sessionID == "" {
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": enabled})
		return
	}
	enabled = h.effectiveSessionAdvisorEnabled(sessionID, enabled)
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "session_id": sessionID})
}

// HandleSetAdvisorEnabled flips the advisor tool on/off. With a session_id it is
// scoped to that one chat session: the session's live agent is updated and the
// override is persisted to its transcript metadata (survives resume/restart);
// every other session is untouched. Without a session_id it keeps the original
// process-wide runtime behavior for the Settings → Advisor form and the
// pre-session sidebar fallback. Neither path writes the global config.
func (h *Handler) HandleSetAdvisorEnabled(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled   bool   `json:"enabled"`
		SessionID string `json:"session_id"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" {
		sessionID = strings.TrimSpace(r.URL.Query().Get("session_id"))
	}
	if sessionID != "" {
		// A typo would otherwise persist an orphan override that can never take
		// effect; require the session to resolve.
		if h.sessionProjectRoot(sessionID) == "" {
			writeError(w, http.StatusNotFound, "session not found")
			return
		}
		if err := h.applySessionAdvisorEnabled(sessionID, req.Enabled); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		// Session-tagged push: only the requesting chat's sidebar re-renders.
		h.pushSessionStatusSnapshot(sessionID)
		writeJSON(w, http.StatusOK, map[string]any{"enabled": req.Enabled, "session_id": sessionID})
		return
	}

	h.mu.Lock()
	h.advisorEnabled = req.Enabled
	for _, as := range h.agents {
		if as.agent != nil {
			as.agent.SetAdvisorEnabled(req.Enabled)
		}
	}
	if h.rc != nil {
		if ag := h.rc.Agent(); ag != nil {
			ag.SetAdvisorEnabled(req.Enabled)
		}
	}
	h.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]bool{"enabled": req.Enabled})
}

// HandleGetOcrEnabled reports whether the OCR tool is currently enabled and
// which model it uses. Reads from the handler's cached config which is kept
// in sync with the TUI config.
func (h *Handler) HandleGetOcrEnabled(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	enabled := false
	model := ""
	if h.cfg != nil {
		enabled = h.cfg.Ocode.Ocr.Enabled
		backend := h.cfg.Ocode.Ocr.Backend
		if backend == "" {
			backend = "openai-compat"
		}
		switch backend {
		case "paddle":
			model = h.cfg.Ocode.Ocr.Paddle.Variant
		default:
			model = h.cfg.Ocode.Ocr.OpenAI.Model
		}
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]interface{}{"enabled": enabled, "model": model})
}

// HandleSetOcrEnabled flips the OCR tool on/off. This is persisted to config
// (unlike the advisor toggle, which is session-only).
func (h *Handler) HandleSetOcrEnabled(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}

	h.mu.Lock()
	h.cfg.Ocode.Ocr.Enabled = req.Enabled
	config.SaveOcrConfig(h.cfg.Ocode.Ocr)
	h.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]bool{"enabled": req.Enabled})
}

// HandleSetOcrModel sets the OCR model. This is persisted to config.
func (h *Handler) HandleSetOcrModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string `json:"model"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	h.mu.Lock()
	backend := h.cfg.Ocode.Ocr.Backend
	if backend == "" {
		backend = "openai-compat"
	}
	switch backend {
	case "paddle":
		h.cfg.Ocode.Ocr.Paddle.Variant = req.Model
	default:
		h.cfg.Ocode.Ocr.OpenAI.Model = req.Model
	}
	config.SaveOcrConfig(h.cfg.Ocode.Ocr)
	h.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]string{"model": req.Model})
}

// HandleGetOcrConfig returns the full OCR configuration.
func (h *Handler) HandleGetOcrConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := ocr.DefaultOcrConfig()
	if h.cfg != nil {
		cfg = h.cfg.Ocode.Ocr
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, cfg)
}

// HandleGetComputerUseConfig returns the persisted computer-use setting and
// the platform-specific status lines shared with the TUI.
func (h *Handler) HandleGetComputerUseConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.DefaultComputerUseConfig()
	if h.cfg != nil {
		cfg = h.cfg.Ocode.ComputerUse
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":      cfg.Enabled,
		"status_lines": computer.StatusLines(cfg),
	})
}

// HandleSetComputerUseConfig persists the computer-use setting and returns
// the resulting setting plus the shared platform status lines.
func (h *Handler) HandleSetComputerUseConfig(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(r.Body)
	var payload struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decoder.Decode(&payload); err != nil || payload.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req := config.ComputerUseConfig{Enabled: *payload.Enabled}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	h.mu.Unlock()

	h.computerUseMu.Lock()
	defer h.computerUseMu.Unlock()

	if err := config.SaveComputerUseConfig(req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	h.mu.Lock()
	h.cfg.Ocode.ComputerUse = req
	h.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":      req.Enabled,
		"status_lines": computer.StatusLines(req),
	})
}

// HandleRequestComputerUsePermissions triggers the operating-system permission
// prompts the computer tool needs on the current platform and returns a
// human-readable report. It is best-effort and never changes persisted config:
// on platforms with no explicit grant (Windows/Linux) it returns an
// informational report. The report is advisory, not a hard readiness gate.
func (h *Handler) HandleRequestComputerUsePermissions(w http.ResponseWriter, r *http.Request) {
	fn := h.requestComputerPermissions
	if fn == nil {
		fn = computer.RequestPermissions
	}
	writeJSON(w, http.StatusOK, fn(r.Context()))
}

// HandleSetOcrConfig updates the full OCR configuration.
func (h *Handler) HandleSetOcrConfig(w http.ResponseWriter, r *http.Request) {
	var req ocr.OcrConfig
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	h.mu.Lock()
	h.cfg.Ocode.Ocr = req
	config.SaveOcrConfig(req)
	h.mu.Unlock()

	writeJSON(w, http.StatusOK, req)
}

// HandleGetOcrModels returns the list of available models from each OCR backend.
func (h *Handler) HandleGetOcrModels(w http.ResponseWriter, r *http.Request) {
	type backendModels struct {
		Name   string   `json:"name"`
		Models []string `json:"models"`
		Error  string   `json:"error,omitempty"`
	}
	var result struct {
		Backends []backendModels `json:"backends"`
	}

	// Read the configured OCR base URLs so we contact the user's actual
	// endpoint, not always the default localhost:1234.
	var ocrCfg ocr.OcrConfig
	h.mu.Lock()
	if h.cfg != nil {
		ocrCfg = h.cfg.Ocode.Ocr
	} else {
		ocrCfg = ocr.DefaultOcrConfig()
	}
	h.mu.Unlock()

	for _, name := range ocr.List() {
		be := ocr.Get(name)
		if be == nil {
			continue
		}
		// Pass the backend-specific base URL so ListModels contacts the
		// user's configured endpoint instead of the built-in default.
		baseURL := ""
		apiKey := ""
		isLMStudio := false
		switch name {
		case "openai-compat":
			baseURL = ocrCfg.OpenAI.BaseURL
			isLMStudio = ocrCfg.Backend == "lmstudio" || ocr.LooksLikeLMStudioBaseURL(baseURL)
			// Resolve the token in priority order (explicit config → base-URL
			// match → "lmstudio"-named credential). The last step is what makes
			// an already-connected LM Studio work: its credential is saved by
			// provider name with no base_url, so a base-URL match alone misses
			// it and the request 401s, yielding an empty model list.
			apiKey = auth.ResolveOpenAICompatKey(ocrCfg.OpenAI.APIKey, baseURL, isLMStudio)
		case "paddle":
			baseURL = ocrCfg.Paddle.Endpoint
		}
		models, err := be.ListModels(r.Context(), baseURL, apiKey)
		if err != nil {
			// Surface the reason instead of silently dropping the backend:
			// the most common cause of an "empty" OCR model list is that the
			// configured endpoint (e.g. LM Studio at base_url) is unreachable.
			log.Printf("ocr: backend %q ListModels failed (baseURL=%q): %v", name, baseURL, err)
			result.Backends = append(result.Backends, backendModels{
				Name:  name,
				Error: err.Error(),
			})
			continue
		}
		if len(models) == 0 {
			log.Printf("ocr: backend %q returned no models (baseURL=%q)", name, baseURL)
			result.Backends = append(result.Backends, backendModels{
				Name:  name,
				Error: "no models available at " + baseURL,
			})
			continue
		}
		// Report an LM Studio endpoint as "lmstudio", mirroring the TUI picker,
		// so the web OCR model picker can list its models.
		if isLMStudio {
			name = "lmstudio"
		}
		result.Backends = append(result.Backends, backendModels{
			Name:   name,
			Models: models,
		})
	}

	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) HandleListAgents(w http.ResponseWriter, r *http.Request) {
	specs := agent.PrimaryAgentSpecs()
	type agentInfo struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	out := make([]agentInfo, len(specs))
	for i, s := range specs {
		out[i] = agentInfo{Name: s.Name, Description: s.Description}
	}
	writeJSON(w, http.StatusOK, out)
}

// ── Mask (secret redaction) config ─────────────────────────────────────────

// HandleGetMaskConfig returns the current mask/redaction config.
func (h *Handler) HandleGetMaskConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	enabled := false
	mode := "lenient"
	model := ""
	baseURL := ""
	failMode := ""
	allowRemoteTier2 := false
	var skipLLMIfClean *bool
	customWords := []string{}
	piiCategories := []string{}
	if h.cfg != nil {
		rc := h.cfg.Ocode.Security.Redaction
		enabled = rc.Enabled
		mode = config.ResolveRedactionMode(rc)
		model = rc.Model
		baseURL = rc.BaseURL
		failMode = rc.FailMode
		allowRemoteTier2 = rc.AllowRemoteTier2
		skipLLMIfClean = rc.SkipLLMIfClean
		customWords = rc.CustomWords
		piiCategories = rc.PIICategories
	}
	h.mu.Unlock()
	if customWords == nil {
		customWords = []string{}
	}
	if piiCategories == nil {
		piiCategories = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"enabled":            enabled,
		"mode":               mode,
		"model":              model,
		"base_url":           baseURL,
		"fail_mode":          failMode,
		"allow_remote_tier2": allowRemoteTier2,
		"skip_llm_if_clean":  skipLLMIfClean,
		"custom_words":       customWords,
		"pii_categories":     piiCategories,
		"config_load_error":  h.configLoadErr,
	})
}

// HandleSetMaskEnabled toggles secret redaction on/off.
func (h *Handler) HandleSetMaskEnabled(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}

	h.mu.Lock()
	h.cfg.Ocode.Security.Redaction.Enabled = req.Enabled
	config.SaveSecurityRedaction(func(rc *config.RedactionConfig) {
		rc.Enabled = req.Enabled
	})
	h.mu.Unlock()

	// Propagate to live agent sessions so the toggle takes effect immediately.
	h.applyRedactionToLiveSessions(h.cfg.Ocode.Security.Redaction)

	writeJSON(w, http.StatusOK, map[string]bool{"enabled": req.Enabled})
}

// HandleSetMaskMode sets the redaction mode (lenient/full).
func (h *Handler) HandleSetMaskMode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	if err := readBodyJSON(r, &req); err != nil || (req.Mode != "lenient" && req.Mode != "full") {
		writeError(w, http.StatusBadRequest, "mode must be 'lenient' or 'full'")
		return
	}

	h.mu.Lock()
	h.cfg.Ocode.Security.Redaction.Mode = req.Mode
	config.SaveSecurityRedaction(func(rc *config.RedactionConfig) {
		rc.Mode = req.Mode
	})
	h.mu.Unlock()

	// Mode only affects scanning behaviour; re-apply so live sessions pick it up.
	h.applyRedactionToLiveSessions(h.cfg.Ocode.Security.Redaction)

	writeJSON(w, http.StatusOK, map[string]string{"mode": req.Mode})
}

// HandleSetMaskModel sets the tier-2 scanning model for secret redaction.
func (h *Handler) HandleSetMaskModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string `json:"model"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	h.mu.Lock()
	h.cfg.Ocode.Security.Redaction.Model = req.Model
	config.SaveSecurityRedaction(func(rc *config.RedactionConfig) {
		rc.Model = req.Model
	})
	h.mu.Unlock()

	// Rebuild the tier-2 scanner for live sessions (e.g. a newly chosen local
	// LM Studio model) without restarting the server.
	h.applyRedactionToLiveSessions(h.cfg.Ocode.Security.Redaction)

	writeJSON(w, http.StatusOK, map[string]string{"model": req.Model})
}

func (h *Handler) HandleSetAgent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		SessionID string `json:"session_id,omitempty"`
	}
	if err := readBodyJSON(r, &req); err != nil || req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	spec := agent.FindAgentSpec(req.Name)
	if spec == nil {
		writeError(w, http.StatusNotFound, "agent not found")
		return
	}

	if req.SessionID != "" {
		h.mu.Lock()
		if as, ok := h.agents[agentKey(req.SessionID)]; ok {
			as.agent.SetSpec(spec)
		}
		h.mu.Unlock()
	}

	writeJSON(w, http.StatusOK, map[string]string{"name": spec.Name, "description": spec.Description})
}

// HandleGetTerminalConfig reports the interactive pty terminal's availability
// and scrollback setting for the server's single configured workdir. The
// terminal itself is always enabled; "available" reflects whether the server
// can safely expose it (authentication configured or loopback bind).
func (h *Handler) HandleGetTerminalConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	scrollback := config.DefaultTerminalScrollbackLines
	shell := ""
	workDir := h.workDir
	available := h.terminalAuthConfigured || h.terminalLoopback
	var ocodeCfg config.OcodeConfig
	if h.cfg != nil {
		ocodeCfg = h.cfg.Ocode
		scrollback = config.NormalizeTerminalScrollbackLines(ocodeCfg.TerminalScrollbackLines)
		shell = ocodeCfg.TerminalShell
	}
	h.mu.Unlock()
	if !available {
		workDir = ""
	}

	// Resolve appearance AFTER releasing h.mu: it parses the user's Ghostty
	// files, and h.mu is the map lock every endpoint takes. Reading it under the
	// lock would stall unrelated sessions on filesystem I/O.
	//
	// The read is deliberately re-done on every request instead of being cached
	// behind a reload path: two small files plus one theme cost well under a
	// millisecond, and a stale appearance is a bug the user cannot see or fix.
	ghosttyCfg := loadGhosttyConfig()
	appearance := resolveTerminalAppearance(&ocodeCfg, ghosttyCfg)

	// A `host` names an ocode Remote project. Its shells are the remote's, not
	// this machine's: reporting the local /etc/shells (or the local
	// terminal_shell override) would offer the Settings UI a shell the remote
	// cannot run. The probe is cached per host (remoteShellInfo).
	if host := hostParam(r); host != "" {
		rw, err := h.remoteWorkFor(host, r.URL.Query().Get("project"))
		if err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		info := h.remoteShellInfo(r.Context(), rw)
		writeJSON(w, http.StatusOK, map[string]any{
			"available":        available,
			"scrollback_lines": scrollback,
			"font_family":      appearance.FontFamily,
			"font_size":        appearance.FontSize,
			// Appearance is NOT resolved for a remote host: this handler is
			// running on the remote machine and would read ITS Ghostty config
			// (usually none), not the viewer's. The client fetches the
			// appearance from its own local server and only the shell
			// inventory from here.
			"appearance_scope": "remote",
			// There is no per-host override: the remote picks its own shell,
			// so the picker reads "use the remote default" (empty shell).
			"shell":            "",
			"default_shell":    info.Default,
			"available_shells": remote.SortShells(info.Available),
			"work_dir":         "",
			"remote":           true,
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"available":        available,
		"scrollback_lines": scrollback,
		// font_family/font_size carry the RESOLVED values so a client that does
		// not understand `appearance` still renders the right font.
		"font_family":      appearance.FontFamily,
		"font_size":        appearance.FontSize,
		"shell":            shell,
		"default_shell":    config.DefaultTerminalShell(),
		"available_shells": config.AvailableShells(),
		"work_dir":         workDir,
		"appearance":       appearance,
		"ghostty":          newTerminalGhosttyResponse(ghosttyCfg),
		"appearance_scope": "local",
	})
}

// HandleSetTerminalConfig persists the terminal's scrollback, shell and
// appearance settings. There is no enable/disable toggle: the interactive
// terminal is always enabled. Fields absent from the request keep their
// current stored values.
//
// Appearance is a WHOLE BLOCK: `appearance_source` picks either the resolved
// Ghostty configuration or ocode's own font/cell/theme settings, so the two can
// never be mixed into one terminal.
func (h *Handler) HandleSetTerminalConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ScrollbackLines   *int     `json:"scrollback_lines"`
		FontFamily        *string  `json:"font_family"`
		FontSize          *int     `json:"font_size"`
		Shell             *string  `json:"shell"`
		AppearanceSource  *string  `json:"appearance_source"`
		CellWidthPercent  *float64 `json:"cell_width_percent"`
		CellHeightPercent *float64 `json:"cell_height_percent"`
		Theme             *string  `json:"theme"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ScrollbackLines == nil && req.FontFamily == nil && req.FontSize == nil && req.Shell == nil &&
		req.AppearanceSource == nil && req.CellWidthPercent == nil && req.CellHeightPercent == nil && req.Theme == nil {
		writeError(w, http.StatusBadRequest, "at least one of scrollback_lines, font_family, font_size, shell, appearance_source, cell_width_percent, cell_height_percent, theme is required")
		return
	}

	// ONE transaction for the whole request. Each per-field saver used to repeat
	// the lock + load + full-file write cycle, so a PUT rewrote and re-fenced the
	// config once per field and could fail after persisting a prefix of them.
	// withOcodeConfigLock still serializes concurrent writers on the config-file
	// lock, so nothing decides from a stale pre-read snapshot.
	values, err := config.SaveTerminalConfig(config.TerminalConfigDelta{
		ScrollbackLines:   req.ScrollbackLines,
		FontFamily:        req.FontFamily,
		FontSize:          req.FontSize,
		Shell:             req.Shell,
		AppearanceSource:  req.AppearanceSource,
		CellWidthPercent:  req.CellWidthPercent,
		CellHeightPercent: req.CellHeightPercent,
		Theme:             req.Theme,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}

	h.mu.Lock()
	if h.cfg != nil {
		// Adopt the values the save actually WROTE (it loaded the file under the
		// lock), not a second normalization of the request: memory and disk cannot
		// diverge, including for fields this request did not name.
		h.cfg.Ocode.TerminalScrollbackLines = values.ScrollbackLines
		h.cfg.Ocode.TerminalFontFamily = values.FontFamily
		h.cfg.Ocode.TerminalFontSize = values.FontSize
		h.cfg.Ocode.TerminalShell = values.Shell
		h.cfg.Ocode.TerminalAppearanceSource = values.AppearanceSource
		h.cfg.Ocode.TerminalCellWidthPercent = values.CellWidthPercent
		h.cfg.Ocode.TerminalCellHeightPercent = values.CellHeightPercent
		h.cfg.Ocode.TerminalTheme = values.Theme
	}
	scrollback := config.DefaultTerminalScrollbackLines
	shell := ""
	workDir := h.workDir
	available := h.terminalAuthConfigured || h.terminalLoopback
	var ocodeCfg config.OcodeConfig
	if h.cfg != nil {
		ocodeCfg = h.cfg.Ocode
		scrollback = config.NormalizeTerminalScrollbackLines(ocodeCfg.TerminalScrollbackLines)
		shell = ocodeCfg.TerminalShell
	}
	h.mu.Unlock()

	// Re-resolve outside the lock for the same reason as the GET handler.
	ghosttyCfg := loadGhosttyConfig()
	appearance := resolveTerminalAppearance(&ocodeCfg, ghosttyCfg)

	if !available {
		workDir = ""
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available":        available,
		"scrollback_lines": scrollback,
		"font_family":      appearance.FontFamily,
		"font_size":        appearance.FontSize,
		"shell":            shell,
		"default_shell":    config.DefaultTerminalShell(),
		"available_shells": config.AvailableShells(),
		"work_dir":         workDir,
		"appearance":       appearance,
		"ghostty":          newTerminalGhosttyResponse(ghosttyCfg),
		"appearance_scope": "local",
	})
}

// ── Ocode config sections (web Settings tab) ──────────────────────────────

// HandleGetRecapConfig reports the /recap model selection and timeout.
func (h *Handler) HandleGetRecapConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	model, enabled, timeout := "", false, 0
	if h.cfg != nil {
		model = h.cfg.Ocode.RecapModel
		enabled = h.cfg.Ocode.RecapModelEnabled
		timeout = h.cfg.Ocode.RecapTimeoutSeconds
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"recap_model":           model,
		"recap_model_enabled":   enabled,
		"recap_timeout_seconds": timeout,
	})
}

// HandleSetRecapConfig persists the /recap model selection and timeout.
func (h *Handler) HandleSetRecapConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RecapModel          string `json:"recap_model"`
		RecapModelEnabled   bool   `json:"recap_model_enabled"`
		RecapTimeoutSeconds int    `json:"recap_timeout_seconds"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := config.SaveOcodeRecapConfig(req.RecapModel, req.RecapModelEnabled, req.RecapTimeoutSeconds); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}

	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.RecapModel = req.RecapModel
		h.cfg.Ocode.RecapModelEnabled = req.RecapModelEnabled
		h.cfg.Ocode.RecapTimeoutSeconds = req.RecapTimeoutSeconds
	}
	h.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"recap_model":           req.RecapModel,
		"recap_model_enabled":   req.RecapModelEnabled,
		"recap_timeout_seconds": req.RecapTimeoutSeconds,
	})
}

// HandleGetExplorerModel reports the explorer agent (explore/scout) model
// override and whether it is enabled. When disabled or unset, those agents
// fall back to the small model, then the main model — see
// agent.injectPurposeModelIfEligible.
func (h *Handler) HandleGetExplorerModel(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	model, enabled := "", false
	if h.cfg != nil {
		model = h.cfg.Ocode.ExplorerModel
		enabled = h.cfg.Ocode.ExplorerModelEnabled
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   model,
		"enabled": enabled,
	})
}

// HandleSetExplorerModel persists the explorer agent model override and/or
// enabled gate.
func (h *Handler) HandleSetExplorerModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model   string `json:"model"`
		Enabled *bool  `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	if req.Enabled != nil {
		if err := config.SaveExplorerModelEnabled(*req.Enabled); err != nil {
			h.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
			return
		}
		h.cfg.Ocode.ExplorerModelEnabled = *req.Enabled
	}
	if req.Model != "" {
		model := req.Model
		if model == "auto" {
			model = ""
		}
		if err := config.SaveExplorerModel(model); err != nil {
			h.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
			return
		}
		h.cfg.Ocode.ExplorerModel = model
	}
	model, enabled := h.cfg.Ocode.ExplorerModel, h.cfg.Ocode.ExplorerModelEnabled
	h.mu.Unlock()

	h.pushStatusSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   model,
		"enabled": enabled,
	})
}

// HandleGetContextModel reports the context agent (context/doc-sync) model
// override and whether it is enabled. When disabled or unset, those agents
// fall back to the small model, then the main model — see
// agent.injectPurposeModelIfEligible.
func (h *Handler) HandleGetContextModel(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	model, enabled := "", false
	if h.cfg != nil {
		model = h.cfg.Ocode.ContextModel
		enabled = h.cfg.Ocode.ContextModelEnabled
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   model,
		"enabled": enabled,
	})
}

// HandleSetContextModel persists the context agent model override and/or
// enabled gate.
func (h *Handler) HandleSetContextModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model   string `json:"model"`
		Enabled *bool  `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	if req.Enabled != nil {
		if err := config.SaveContextModelEnabled(*req.Enabled); err != nil {
			h.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
			return
		}
		h.cfg.Ocode.ContextModelEnabled = *req.Enabled
	}
	if req.Model != "" {
		model := req.Model
		if model == "auto" {
			model = ""
		}
		if err := config.SaveContextModel(model); err != nil {
			h.mu.Unlock()
			writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
			return
		}
		h.cfg.Ocode.ContextModel = model
	}
	model, enabled := h.cfg.Ocode.ContextModel, h.cfg.Ocode.ContextModelEnabled
	h.mu.Unlock()

	h.pushStatusSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"model":   model,
		"enabled": enabled,
	})
}

// HandleGetCommitMsgConfig reports the commit-message generation model and prompt.
func (h *Handler) HandleGetCommitMsgConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	model, prompt := "", ""
	if h.cfg != nil {
		model = h.cfg.Ocode.CommitMsgModel
		prompt = h.cfg.Ocode.CommitMsgPrompt
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"commit_msg_model":  model,
		"commit_msg_prompt": prompt,
	})
}

// HandleSetCommitMsgConfig persists the commit-message generation model and prompt.
func (h *Handler) HandleSetCommitMsgConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CommitMsgModel  string `json:"commit_msg_model"`
		CommitMsgPrompt string `json:"commit_msg_prompt"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveOcodeCommitMsgConfig(req.CommitMsgModel, req.CommitMsgPrompt); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.CommitMsgModel = req.CommitMsgModel
		h.cfg.Ocode.CommitMsgPrompt = req.CommitMsgPrompt
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"commit_msg_model":  req.CommitMsgModel,
		"commit_msg_prompt": req.CommitMsgPrompt,
	})
}

// HandleGetGitConfig reports the shared git behaviour block (Settings → Git).
func (h *Handler) HandleGetGitConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.GitConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.Git
	}
	h.mu.Unlock()
	cfg = config.NormalizeGitConfig(cfg)
	writeJSON(w, http.StatusOK, map[string]any{
		"pull_strategy": cfg.PullStrategy,
	})
}

// HandleSetGitConfig persists the shared git behaviour block. The strategy is
// always one of "rebase" (default) or "merge"; an omitted or unknown value is
// rejected rather than silently persisted as the default.
func (h *Handler) HandleSetGitConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PullStrategy string `json:"pull_strategy"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.PullStrategy == "" {
		writeError(w, http.StatusBadRequest, "pull_strategy is required")
		return
	}
	cfg := config.GitConfig{PullStrategy: req.PullStrategy}
	if err := cfg.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg = config.NormalizeGitConfig(cfg)
	if err := config.SaveOcodeGitConfig(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.Git = cfg
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"pull_strategy": cfg.PullStrategy,
	})
}

// HandleGetCompactConfig reports the auto-compact settings block.
func (h *Handler) HandleGetCompactConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.CompactConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.Compact
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, cfg)
}

// HandleSetCompactConfig persists the auto-compact settings block as a PARTIAL
// update: the body carries only the keys the caller changed, and they are
// merged onto the block read fresh from disk (see
// config.SaveOcodeCompactConfigPatch). Three independent controls write this
// block — the CoworkSidebar compaction on/off toggle, the model picker's direct
// persist, and the Settings → Compact form — so a replace-everything write made
// a single-field change reset all the others, and made a full body that another
// control had already superseded lose that control's edit.
//
// A Settings form that sends every key still behaves exactly like a replace,
// because every field is then present. An explicit zero (the picker's "Clear"
// sends "", a threshold reset sends 0) is written; only an ABSENT key is left
// alone.
//
// The response is the merged block as saved, not an echo of the request, so a
// caller can refresh from it without a follow-up GET.
func (h *Handler) HandleSetCompactConfig(w http.ResponseWriter, r *http.Request) {
	var patch config.CompactConfigPatch
	if err := readBodyJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if patch.IsEmpty() {
		// Otherwise this would still rewrite the config file and fire
		// OnConfigSaved for a no-op, so a client bug would look like a save.
		writeError(w, http.StatusBadRequest, "at least one compact setting is required")
		return
	}

	h.mu.Lock()
	cfgLoaded := h.cfg != nil
	h.mu.Unlock()
	if !cfgLoaded {
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	// The disk write is a cross-process read-modify-write that can wait ~5s on a
	// contended lock file. h.mu is the short-lived map lock every other
	// session's send and the run-state polls take, so it is NOT held across the
	// save (same rule as HandleSetSpeechSummaryConfig); the config file lock
	// already serializes concurrent writers. Holding it here stalled the whole
	// server behind one config PUT.
	merged, err := saveCompactConfigPatch(patch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	h.cfg.Ocode.Compact = merged
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, merged)
}

// saveCompactConfigPatch is the disk write used by HandleSetCompactConfig, a
// package-level var so a test can block it and prove h.mu is not held across
// the write.
var saveCompactConfigPatch = func(patch config.CompactConfigPatch) (config.CompactConfig, error) {
	return config.SaveOcodeCompactConfigPatch(patch)
}

// saveSecurityRedactionPatch is the disk write used by HandleSetMaskAdvanced, a
// package-level var so a test can block it and prove h.mu is not held across
// the write.
var saveSecurityRedactionPatch = func(mutate func(*config.RedactionConfig)) error {
	return config.SaveSecurityRedaction(mutate)
}

// HandleGetPermissionConcerns reports the catalog of judge concern categories the
// user may switch off (Settings → Permissions, "Categories the judge must
// enforce"). The catalog lives in the agent package next to the Jev rubric, so
// the checkboxes, the rubric and the chat judge prompt share one vocabulary and
// cannot drift; each entry carries the caveat for categories a deterministic Go
// guard already covers.
func (h *Handler) HandleGetPermissionConcerns(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"concerns": agent.RelaxableConcerns()})
}

// HandleGetAutoPermissionConfig reports the LLM auto-approval block.
func (h *Handler) HandleGetAutoPermissionConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.AutoPermissionConfig{}
	if h.cfg != nil && h.cfg.Ocode.Permissions.Auto != nil {
		cfg = *h.cfg.Ocode.Permissions.Auto
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, cfg)
}

// HandleSetAutoPermissionConfig persists the auto-approval block. The Model
// field is owned exclusively by the /permissions model setter, so it is
// preserved from the current config rather than taken from the request.
func (h *Handler) HandleSetAutoPermissionConfig(w http.ResponseWriter, r *http.Request) {
	var req config.AutoPermissionConfig
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveOcodeAutoPermissionConfig(req); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	preservedModel := ""
	if h.cfg != nil {
		if h.cfg.Ocode.Permissions.Auto != nil {
			preservedModel = h.cfg.Ocode.Permissions.Auto.Model
		}
		req.Model = preservedModel
		h.cfg.Ocode.Permissions.Auto = &req
	}
	// Push the new auto-permission config to every live agent so the change
	// takes effect on the running chat's very next judge call instead of only
	// after that session's agent is rebuilt. allAgents is safe under h.mu (see
	// HandleSetPermission). The PermissionManager stores it behind atomics, so
	// this cannot tear a turn's in-flight judge read.
	for _, a := range h.allAgents() {
		if pm := a.Permissions(); pm != nil {
			pm.SetAutoPermissionConfig(&req)
		}
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, req)
}

// allowedHostsDTO carries permissions.allowed_hosts over the wire. Each entry is
// a host or a URL prefix (host plus path, such as example.com/docs).
type allowedHostsDTO struct {
	Hosts []string `json:"hosts"`
}

// HandleGetAllowedHostsConfig reports the persisted whitelist: hosts or URL
// prefixes the agent may fetch or open without a permission prompt. A listed
// request is not sent to the outbound-request judge and its page is not
// content-scanned.
func (h *Handler) HandleGetAllowedHostsConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	hosts := []string{}
	if h.cfg != nil {
		hosts = append(hosts, h.cfg.Ocode.Permissions.AllowedHosts...)
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, allowedHostsDTO{Hosts: hosts})
}

// HandleSetAllowedHostsConfig replaces the persisted whitelist. Each entry, a
// host or a URL prefix, is normalised with agent.NormalizeAllowedHost. An entry
// that normalises to nothing is rejected by name, so a typo cannot silently drop
// out of the list. A listed host or URL prefix is fetched or opened with no
// permission prompt, no outbound judge call and no content scan. The saved list
// is pushed to every live agent, as the auto-permission config is.
func (h *Handler) HandleSetAllowedHostsConfig(w http.ResponseWriter, r *http.Request) {
	var req allowedHostsDTO
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	normalised := make([]string, 0, len(req.Hosts))
	for _, raw := range req.Hosts {
		host := agent.NormalizeAllowedHost(raw)
		if host == "" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid allowed host %q: expected a host or URL prefix such as app.example.com, *.example.com or example.com/docs", raw))
			return
		}
		normalised = append(normalised, host)
	}
	saved := config.NormalizeAllowedHostList(normalised)
	if err := config.SaveOcodeAllowedHosts(saved); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.Permissions.AllowedHosts = saved
	}
	// allAgents is safe under h.mu (see HandleSetAutoPermissionConfig). The
	// PermissionManager reads its list from a copy-on-write table, so a turn's
	// in-flight Decide sees either the old list or the new one, never a mix.
	for _, a := range h.allAgents() {
		if pm := a.Permissions(); pm != nil {
			pm.SetAllowedHosts(saved)
		}
	}
	h.mu.Unlock()
	reply := saved
	if reply == nil {
		reply = []string{}
	}
	writeJSON(w, http.StatusOK, allowedHostsDTO{Hosts: reply})
}

// contentGuardPermissionDTO carries permissions.content_guard over the wire.
// allowed_urls is the browser content-guard-only whitelist; browser_enabled
// toggles the browser content guardrail (default true).
type contentGuardPermissionDTO struct {
	AllowedURLs    []string `json:"allowed_urls"`
	BrowserEnabled bool     `json:"browser_enabled"`
}

// contentGuardPermissionRequest is the PUT body. BrowserEnabled is required so a
// client that omits it cannot silently switch the guard off.
type contentGuardPermissionRequest struct {
	AllowedURLs    []string `json:"allowed_urls"`
	BrowserEnabled *bool    `json:"browser_enabled"`
}

// HandleGetContentGuardPermissionConfig reports the persisted browser
// content-guardrail settings, defaulting browser_enabled to true when unset.
func (h *Handler) HandleGetContentGuardPermissionConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	allowed := []string{}
	enabled := true
	if h.cfg != nil {
		cg := h.cfg.Ocode.Permissions.ContentGuard
		if cg != nil {
			allowed = append(allowed, cg.AllowedURLs...)
		}
		enabled = cg.BrowserGuardEnabled()
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, contentGuardPermissionDTO{AllowedURLs: allowed, BrowserEnabled: enabled})
}

// HandleSetContentGuardPermissionConfig replaces permissions.content_guard. Each
// URL entry uses the allowed-hosts normalization and is rejected by name when it
// normalizes to nothing. The saved list and toggle are pushed to every live
// agent, like allowed_hosts and the auto-permission config.
func (h *Handler) HandleSetContentGuardPermissionConfig(w http.ResponseWriter, r *http.Request) {
	var req contentGuardPermissionRequest
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.BrowserEnabled == nil {
		writeError(w, http.StatusBadRequest, "browser_enabled is required")
		return
	}
	normalised := make([]string, 0, len(req.AllowedURLs))
	for _, raw := range req.AllowedURLs {
		host := agent.NormalizeAllowedHost(raw)
		if host == "" {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid content guard allowed URL %q: expected a host or URL prefix such as app.example.com, *.example.com or example.com/docs", raw))
			return
		}
		normalised = append(normalised, host)
	}
	saved := config.NormalizeAllowedHostList(normalised)
	enabled := *req.BrowserEnabled
	savedCfg := &config.PermissionContentGuardConfig{BrowserEnabled: &enabled, AllowedURLs: saved}
	if err := config.SaveOcodeContentGuardPermission(savedCfg); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.Permissions.ContentGuard = savedCfg.Clone()
	}
	for _, a := range h.allAgents() {
		if pm := a.Permissions(); pm != nil {
			pm.SetContentGuardAllowedURLs(saved)
			pm.SetContentGuardBrowserEnabled(enabled)
		}
	}
	h.mu.Unlock()
	reply := saved
	if reply == nil {
		reply = []string{}
	}
	writeJSON(w, http.StatusOK, contentGuardPermissionDTO{AllowedURLs: reply, BrowserEnabled: enabled})
}

// discoveryConfigDTO carries DiscoveryConfig over the wire. DiscoveryConfig has
// no Go struct tags — the keys below match the hand-mapped discoveryMap keys in
// writeOcodeConfigFile exactly.
type discoveryConfigDTO struct {
	Enabled          bool     `json:"enabled"`
	EmbeddingModel   string   `json:"embedding_model"`
	EmbeddingBackend string   `json:"embedding_backend"`
	LocalModelStatus string   `json:"local_model_status"`
	LocalServerURL   string   `json:"local_server_url"`
	PinnedSkills     []string `json:"pinned_skills"`
	IgnorePaths      []string `json:"ignore_paths"`
}

// HandleGetDiscoveryConfig reports the discovery-based skill/MCP retrieval settings.
func (h *Handler) HandleGetDiscoveryConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	d := config.DiscoveryConfig{}
	if h.cfg != nil {
		d = h.cfg.Ocode.Discovery
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, discoveryConfigDTO{
		Enabled: d.Enabled, EmbeddingModel: d.EmbeddingModel, EmbeddingBackend: d.EmbeddingBackend,
		LocalModelStatus: d.LocalModelStatus, LocalServerURL: d.LocalServerURL,
		PinnedSkills: d.PinnedSkills, IgnorePaths: d.IgnorePaths,
	})
}

// HandleSetDiscoveryConfig persists the discovery-based skill/MCP retrieval settings.
func (h *Handler) HandleSetDiscoveryConfig(w http.ResponseWriter, r *http.Request) {
	var req discoveryConfigDTO
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cfg := config.DiscoveryConfig{
		Enabled: req.Enabled, EmbeddingModel: req.EmbeddingModel, EmbeddingBackend: req.EmbeddingBackend,
		LocalModelStatus: req.LocalModelStatus, LocalServerURL: req.LocalServerURL,
		PinnedSkills: req.PinnedSkills, IgnorePaths: req.IgnorePaths,
	}
	if err := config.SaveOcodeDiscoveryConfig(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.Discovery = cfg
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, req)
}

// permissionModeConfigDTO carries the persisted default permission mode over
// the wire, separate from the live-only PUT /api/permissions/mode.
type permissionModeConfigDTO struct {
	Mode string `json:"mode"`
	Note string `json:"note,omitempty"`
}

// HandleGetPermissionModeConfig reports the persisted default permission mode
// (what new TUI/web/RC sessions start in), not the current live mode — see
// GET /api/permissions for that.
func (h *Handler) HandleGetPermissionModeConfig(w http.ResponseWriter, r *http.Request) {
	// Read the persisted default from disk so a change made via Settings (or
	// an external edit) is reflected without a server restart.
	mode := string(agent.PermissionModeNormal)
	if ocfg, err := config.LoadOcodeConfigCopy(); err == nil && ocfg != nil && ocfg.Permissions.Mode != "" {
		mode = ocfg.Permissions.Mode
	}
	note := ""
	if mode == string(agent.PermissionModeSandbox) {
		note = "sandbox = integrity-only write confinement; reads, network egress, and execution remain open — NOT secret/confidentiality protection"
	}
	writeJSON(w, http.StatusOK, permissionModeConfigDTO{Mode: mode, Note: note})
}

// HandleSetPermissionModeConfig persists the default permission mode that new
// TUI/web/RC sessions start in. This does not touch any live agent — pair it
// with PUT /api/permissions/mode to also change the mode for the current
// session. sandbox is a valid default (Decision 2 in
// docs/superpowers/plans/2026-08-31-shell-sandbox/INDEX.md was superseded by
// explicit owner request); cron jobs are unaffected, as they resolve their
// own per-job permission mode independently (scheduler_runner.go).
func (h *Handler) HandleSetPermissionModeConfig(w http.ResponseWriter, r *http.Request) {
	var req permissionModeConfigDTO
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	mode := agent.PermissionMode(req.Mode)
	switch mode {
	case agent.PermissionModeNormal, agent.PermissionModeYOLO, agent.PermissionModeLocked, agent.PermissionModeSandbox:
		// accepted
	default:
		writeError(w, http.StatusBadRequest, "mode must be one of normal, yolo, locked, sandbox")
		return
	}
	if err := config.SavePermissionModeSwitch(string(mode)); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.Permissions.Mode = string(mode)
	}
	h.mu.Unlock()
	note := ""
	if string(mode) == string(agent.PermissionModeSandbox) {
		note = "sandbox = integrity-only write confinement; reads, network egress, and execution remain open — NOT secret/confidentiality protection"
	}
	writeJSON(w, http.StatusOK, permissionModeConfigDTO{Mode: string(mode), Note: note})
}

// HandleGetTUIConfigSection reports the TUI theme/input/keybind settings.
func (h *Handler) HandleGetTUIConfigSection(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.TUIConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.TUI
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, cfg)
}

// HandleSetTUIConfigSection persists the TUI theme/input/keybind settings.
func (h *Handler) HandleSetTUIConfigSection(w http.ResponseWriter, r *http.Request) {
	var req config.TUIConfig
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveOcodeTUIConfig(req); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.TUI = req
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, req)
}

// HandleGetEditorConfig reports the editor/editor-mode/ide-mode settings.
func (h *Handler) HandleGetEditorConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	editor, editorMode, ideMode := "", "", ""
	if h.cfg != nil {
		editor = h.cfg.Ocode.Editor
		editorMode = h.cfg.Ocode.EditorMode
		ideMode = h.cfg.Ocode.IDEMode
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"editor": editor, "editor_mode": editorMode, "ide_mode": ideMode,
	})
}

// HandleSetEditorConfig persists the editor/editor-mode/ide-mode settings.
func (h *Handler) HandleSetEditorConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Editor     string `json:"editor"`
		EditorMode string `json:"editor_mode"`
		IDEMode    string `json:"ide_mode"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveOcodeEditorConfig(req.Editor, req.EditorMode, req.IDEMode); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.Editor = req.Editor
		h.cfg.Ocode.EditorMode = req.EditorMode
		h.cfg.Ocode.IDEMode = req.IDEMode
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"editor": req.Editor, "editor_mode": req.EditorMode, "ide_mode": req.IDEMode,
	})
}

// HandleGetImageGenConfig reports the image-generation settings.
func (h *Handler) HandleGetImageGenConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.ImageGenConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.ImageGen
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, cfg)
}

// HandleSetImageGenConfig persists the image-generation settings.
func (h *Handler) HandleSetImageGenConfig(w http.ResponseWriter, r *http.Request) {
	var req config.ImageGenConfig
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveImageGenConfig(req); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.ImageGen = req
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, req)
}

// HandleGetVideoGenConfig reports the video-generation settings.
func (h *Handler) HandleGetVideoGenConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.VideoGenConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.VideoGen
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, cfg)
}

// HandleSetVideoGenConfig persists the video-generation settings.
func (h *Handler) HandleSetVideoGenConfig(w http.ResponseWriter, r *http.Request) {
	var req config.VideoGenConfig
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveVideoGenConfig(req); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.VideoGen = req
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, req)
}

// HandleGetAudioGenConfig reports the audio-generation settings.
func (h *Handler) HandleGetAudioGenConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.AudioGenConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.AudioGen
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, cfg)
}

// HandleSetAudioGenConfig persists the audio-generation settings.
func (h *Handler) HandleSetAudioGenConfig(w http.ResponseWriter, r *http.Request) {
	var req config.AudioGenConfig
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveAudioGenConfig(req); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.AudioGen = req
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, req)
}

// pathsProjectRoot resolves the project whose extra_allowed_paths a paths
// request addresses: session_id wins (canonical registered root), then an
// explicit project= (an exact registered project root), then the server's
// default project. Extra dirs are per project, never process-global.
func (h *Handler) pathsProjectRoot(r *http.Request) (string, error) {
	if r != nil {
		q := r.URL.Query()
		if sid := strings.TrimSpace(q.Get("session_id")); sid != "" {
			if h.sessions != nil {
				// Resolve also finds a saved session not yet loaded into memory
				// (for example after a server restart); Lookup only checks memory.
				if entry, err := h.sessions.Resolve(sid); err == nil && entry != nil && entry.ProjectRoot != "" {
					return entry.ProjectRoot, nil
				}
			}
			return "", fmt.Errorf("session %q not found", sid)
		}
		if p := strings.TrimSpace(q.Get("project")); p != "" {
			if expanded, err := projects.ExpandHome(p); err == nil {
				p = expanded
			}
			for _, root := range h.allowedProjectRoots() {
				if root == p || sameProjectRoot(root, p) {
					return root, nil
				}
			}
			return "", fmt.Errorf("project %q is not registered with this server", p)
		}
	}
	if h.workDir != "" {
		return h.workDir, nil
	}
	return "", nil
}

// projectExtraAllowedPaths reads one project's extra_allowed_paths from its
// .ocode/settings.json. An empty root yields an empty list.
func (h *Handler) projectExtraAllowedPaths(root string) ([]string, error) {
	if root == "" {
		return nil, nil
	}
	return config.LoadProjectExtraAllowedPaths(root)
}

// allProjectExtraAllowedPaths returns the per-project extra dirs across every
// registered project. It exists only for UI file surfaces: a Files-tree request
// for an extra dir does not carry the project that owns it. Never use this for
// agent permissions (those follow the session's own project).
func (h *Handler) allProjectExtraAllowedPaths() []string {
	var out []string
	seen := make(map[string]struct{})
	for _, root := range h.allowedProjectRoots() {
		paths, err := h.projectExtraAllowedPaths(root)
		if err != nil {
			log.Printf("extra_allowed_paths: load project %q: %v", root, err)
			continue
		}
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
	return out
}

// refreshProjectExtraAllowedPaths pushes a saved project's extra roots to every
// live agent of that project so adds/removes take effect immediately. Other
// projects' agents are untouched.
func (h *Handler) refreshProjectExtraAllowedPaths(root string, list []string) {
	if root == "" {
		return
	}
	h.mu.Lock()
	ids := make([]string, 0, len(h.agents))
	for id := range h.agents {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	for _, id := range ids {
		if !sameProjectRoot(h.projectRootForSession(id), root) {
			continue
		}
		if as := h.lookupAgentSession(id); as != nil && as.agent != nil {
			as.agent.SetExtraAllowedPaths(list)
		}
	}
	if rc := h.RCBridge(); rc != nil && sameProjectRoot(h.projectRootForSession(rc.SessionID), root) {
		if ag := rc.Agent(); ag != nil {
			ag.SetExtraAllowedPaths(list)
		}
	}
}

func sameProjectRoot(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	return sameExtraRoot(a, b)
}

// projectRootForSession resolves a session's project root for per-project
// settings, falling back to its live agent workdir then the server default.
func (h *Handler) projectRootForSession(id string) string {
	if root := h.sessionProjectRoot(id); root != "" {
		return root
	}
	if as := h.lookupAgentSession(id); as != nil && as.agent != nil {
		if wd := as.agent.WorkDir(); wd != "" {
			return wd
		}
	}
	if h.workDir != "" {
		return h.workDir
	}
	return ""
}

// HandleGetPathsConfig reports the requested project's extra-allowed-paths and
// the global upload-directory setting.
func (h *Handler) HandleGetPathsConfig(w http.ResponseWriter, r *http.Request) {
	root, err := h.pathsProjectRoot(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	extraPaths, err := h.projectExtraAllowedPaths(root)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read project settings: "+err.Error())
		return
	}
	h.mu.Lock()
	uploadDir := ""
	if h.cfg != nil {
		uploadDir = h.cfg.Ocode.UploadDir
	}
	h.mu.Unlock()

	// Mark which Office add-in presets are already granted. Compare through
	// the same normalization the runtime allowlist uses (tilde expansion,
	// absolute path, symlink resolution) so a path stored as "~/..." or with a
	// trailing slash does not read as unchecked.
	allowedRaw := make(map[string]string, len(extraPaths))
	for _, p := range extraPaths {
		if norm, ok := tool.NormalizeRootPath(p); ok {
			if _, seen := allowedRaw[norm]; !seen {
				allowedRaw[norm] = p
			}
		}
	}
	// Copy before marking: a stub or a future shared list must never be mutated
	// by a read-only endpoint.
	presets := h.officeAddinPresets()
	addins := make([]paths.OfficeAddinPath, len(presets))
	copy(addins, presets)
	for i := range addins {
		if norm, ok := tool.NormalizeRootPath(addins[i].Path); ok {
			if raw, granted := allowedRaw[norm]; granted {
				addins[i].Allowed = true
				addins[i].AllowedPath = raw
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"extra_allowed_paths": extraPaths,
		"upload_dir":          uploadDir,
		"office_addin_paths":  addins,
		// platform lets the web label the OS-native file-manager action
		// ("Open in Finder" / "Open in Explorer" / "Open in File Manager")
		// to match the machine the server actually runs on — for a remote
		// host the browser's own navigator.platform would be wrong.
		"platform": runtime.GOOS,
	})
}

// HandleSetPathsConfig persists the requested project's extra-allowed-paths and
// the global upload-directory setting.
func (h *Handler) HandleSetPathsConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExtraAllowedPaths []string `json:"extra_allowed_paths"`
		UploadDir         string   `json:"upload_dir"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	root, err := h.pathsProjectRoot(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if root == "" {
		writeError(w, http.StatusBadRequest, "project is required")
		return
	}
	list, err := config.SaveProjectExtraAllowedPaths(root, req.ExtraAllowedPaths)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save project settings: "+err.Error())
		return
	}
	if err := config.SaveOcodeUploadDir(req.UploadDir); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.UploadDir = req.UploadDir
	}
	h.mu.Unlock()
	h.refreshProjectExtraAllowedPaths(root, list)
	writeJSON(w, http.StatusOK, map[string]any{
		"extra_allowed_paths": list,
		"upload_dir":          req.UploadDir,
	})
}

// HandleAddExtraDir adds one root to the requested project's extra_allowed_paths.
// A relative path is refused: it would resolve against the server's cwd, which
// is "/" for a Finder-launched desktop app.
func (h *Handler) HandleAddExtraDir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	p := strings.TrimSpace(req.Path)
	if !filepath.IsAbs(p) && !strings.HasPrefix(p, "~") {
		writeError(w, http.StatusBadRequest, "path must be absolute")
		return
	}
	if _, ok := tool.NormalizeRootPath(p); !ok {
		writeError(w, http.StatusBadRequest, "path cannot be resolved")
		return
	}
	root, err := h.pathsProjectRoot(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if root == "" {
		writeError(w, http.StatusBadRequest, "project is required")
		return
	}
	list, err := config.AddProjectExtraAllowedPath(root, p, sameExtraRoot)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save project settings: "+err.Error())
		return
	}
	h.refreshProjectExtraAllowedPaths(root, list)
	writeJSON(w, http.StatusOK, map[string]any{"extra_allowed_paths": list})
}

// HandleRemoveExtraDir removes every entry for one root from the requested
// project's extra_allowed_paths.
func (h *Handler) HandleRemoveExtraDir(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	if p == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	root, err := h.pathsProjectRoot(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if root == "" {
		writeError(w, http.StatusBadRequest, "project is required")
		return
	}
	list, err := config.RemoveProjectExtraAllowedPath(root, p, sameExtraRoot)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save project settings: "+err.Error())
		return
	}
	h.refreshProjectExtraAllowedPaths(root, list)
	writeJSON(w, http.StatusOK, map[string]any{"extra_allowed_paths": list})
}

// sameExtraRoot reports whether two extra_allowed_paths entries name one root,
// comparing normalized paths (tilde, symlinks). An entry that cannot be
// normalized, such as one whose parent is gone, matches only its exact string.
func sameExtraRoot(a, b string) bool {
	if a == b {
		return true
	}
	na, okA := tool.NormalizeRootPath(a)
	nb, okB := tool.NormalizeRootPath(b)
	return okA && okB && na == nb
}

// HandleGetLimitsConfig reports the execution limits.
func (h *Handler) HandleGetLimitsConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	maxSteps, maxImageDim, maxConcurrent, undoMaxAgeDelta := 0, 0, 0, 10
	loopStuckThresholdMinutes := config.DefaultLoopStuckThresholdMinutes
	if h.cfg != nil {
		maxSteps = h.cfg.Ocode.MaxSteps
		maxImageDim = h.cfg.Ocode.MaxImageDim
		maxConcurrent = h.cfg.Ocode.MaxConcurrentAgents
		undoMaxAgeDelta = h.cfg.Ocode.UndoMaxAgeDelta
		loopStuckThresholdMinutes = h.cfg.Ocode.LoopStuckThresholdMinutes
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"max_steps":                    maxSteps,
		"image_max_dim":                maxImageDim,
		"max_concurrent_agents":        maxConcurrent,
		"undo_max_age_delta":           undoMaxAgeDelta,
		"loop_stuck_threshold_minutes": loopStuckThresholdMinutes,
	})
}

// HandleSetLimitsConfig persists the execution limits.
func (h *Handler) HandleSetLimitsConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MaxSteps                  int  `json:"max_steps"`
		ImageMaxDim               int  `json:"image_max_dim"`
		MaxConcurrentAgents       int  `json:"max_concurrent_agents"`
		UndoMaxAgeDelta           int  `json:"undo_max_age_delta"`
		LoopStuckThresholdMinutes *int `json:"loop_stuck_threshold_minutes"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// A pointer, because 0 is a valid explicit value (detector off) while an
	// absent key must keep the current value: an older client or cached SPA
	// that does not send the field must not silently turn the detector off
	// on every Limits save.
	h.mu.Lock()
	loopStuckThresholdMinutes := config.DefaultLoopStuckThresholdMinutes
	if h.cfg != nil {
		loopStuckThresholdMinutes = h.cfg.Ocode.LoopStuckThresholdMinutes
	}
	if req.LoopStuckThresholdMinutes != nil {
		loopStuckThresholdMinutes = *req.LoopStuckThresholdMinutes
	}
	h.mu.Unlock()
	if loopStuckThresholdMinutes < 0 {
		writeError(w, http.StatusBadRequest, "loop_stuck_threshold_minutes must be >= 0")
		return
	}
	if err := config.SaveOcodeLimits(req.MaxSteps, req.ImageMaxDim, req.MaxConcurrentAgents, req.UndoMaxAgeDelta, loopStuckThresholdMinutes); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.MaxSteps = req.MaxSteps
		h.cfg.Ocode.MaxImageDim = req.ImageMaxDim
		h.cfg.Ocode.MaxConcurrentAgents = req.MaxConcurrentAgents
		h.cfg.Ocode.UndoMaxAgeDelta = req.UndoMaxAgeDelta
		h.cfg.Ocode.LoopStuckThresholdMinutes = loopStuckThresholdMinutes
	}
	h.mu.Unlock()
	h.applyLimitsToLiveSessions(req.MaxSteps, req.MaxConcurrentAgents, loopStuckThresholdMinutes)
	writeJSON(w, http.StatusOK, map[string]any{
		"max_steps":                    req.MaxSteps,
		"image_max_dim":                req.ImageMaxDim,
		"max_concurrent_agents":        req.MaxConcurrentAgents,
		"undo_max_age_delta":           req.UndoMaxAgeDelta,
		"loop_stuck_threshold_minutes": loopStuckThresholdMinutes,
	})
}

// HandleGetBrowserConfig reports the embedded-browser settings (including
// the HTR companion; HTR port 0 means the managed 3846 default).
//
// htr_port/htr_socket_path stay the *configured* values so the settings UI keeps
// editing the legacy fields. The shared-daemon resolution is reported beside
// them as effective_port/effective_socket plus its provenance, because in
// shared mode the daemon actually used is htrcli's own and its coordinates come
// from htrcli's config, not from what is set here. The token itself is never
// emitted: htr_token_set says only that one is configured.
func (h *Handler) HandleGetBrowserConfig(w http.ResponseWriter, r *http.Request) {
	bcfg := h.htrBrowserConfig()
	chromePath, idleTimeoutMinutes := bcfg.ChromePath, bcfg.IdleTimeoutMinutes
	quality := config.NormalizeScreencastQuality(bcfg.ScreencastQuality)
	shared := cdp.ResolveSharedDaemon(cdp.HTRSharedInput{
		Token:        bcfg.HTRToken,
		Shared:       bcfg.HTRShared,
		LegacyPort:   bcfg.HTRPort,
		LegacySocket: bcfg.HTRSocketPath,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"chrome_path":          chromePath,
		"idle_timeout_minutes": idleTimeoutMinutes,
		"screencast_quality":   quality,
		"htr_enabled":          bcfg.HTREnabled,
		"htr_extension_path":   bcfg.HTRExtensionPath,
		"htrcli_path":          bcfg.HTRCliPath,
		"htr_port":             bcfg.HTRPort,
		"htr_socket_path":      bcfg.HTRSocketPath,
		"htr_native_host_name": bcfg.HTRNativeHostName,
		"htr_shared":           bcfg.HTRShared,
		"htr_token_set":        bcfg.HTRToken != "",
		"effective_port":       shared.Port,
		"effective_socket":     shared.Socket,
		"token_source":         shared.TokenSource,
		"adopt_only":           shared.AdoptOnly,
		"config_path":          shared.ConfigPath,
	})
}

// HandleSetBrowserConfig persists the embedded-browser settings (HTR fields
// optional for backward compatibility).
func (h *Handler) HandleSetBrowserConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChromePath         string `json:"chrome_path"`
		IdleTimeoutMinutes int    `json:"idle_timeout_minutes"`
		ScreencastQuality  int    `json:"screencast_quality"`
		HTREnabled         *bool  `json:"htr_enabled"`
		HTRExtensionPath   string `json:"htr_extension_path"`
		HTRCliPath         string `json:"htrcli_path"`
		HTRPort            *int   `json:"htr_port"`
		HTRSocketPath      string `json:"htr_socket_path"`
		HTRNativeHostName  string `json:"htr_native_host_name"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ScreencastQuality < 0 || req.ScreencastQuality > 100 {
		writeError(w, http.StatusBadRequest, "screencast_quality must be 1-100")
		return
	}
	if req.IdleTimeoutMinutes < 0 {
		writeError(w, http.StatusBadRequest, "idle_timeout_minutes must be >= 0")
		return
	}
	if req.HTRPort != nil && (*req.HTRPort < 0 || *req.HTRPort > 65535) {
		writeError(w, http.StatusBadRequest, "htr_port must be 0-65535")
		return
	}
	if err := config.SaveOcodeBrowserConfig(req.ChromePath, req.IdleTimeoutMinutes, req.ScreencastQuality); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	htrEnabled := true
	htrPort := 0
	h.mu.Lock()
	if h.cfg != nil {
		htrEnabled = h.cfg.Ocode.Browser.HTREnabled
		htrPort = h.cfg.Ocode.Browser.HTRPort
	}
	h.mu.Unlock()
	if req.HTREnabled != nil || req.HTRExtensionPath != "" || req.HTRCliPath != "" || req.HTRPort != nil || req.HTRSocketPath != "" || req.HTRNativeHostName != "" {
		if req.HTREnabled != nil {
			htrEnabled = *req.HTREnabled
		}
		if req.HTRPort != nil {
			htrPort = *req.HTRPort
		}
		if err := config.SaveOcodeHTRConfig(htrEnabled, req.HTRExtensionPath, req.HTRCliPath, htrPort, req.HTRSocketPath, req.HTRNativeHostName); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save htr config: "+err.Error())
			return
		}
	}
	h.mu.Lock()
	if h.cfg != nil {
		if req.ChromePath != "" {
			h.cfg.Ocode.Browser.ChromePath = req.ChromePath
		}
		if req.IdleTimeoutMinutes > 0 {
			h.cfg.Ocode.Browser.IdleTimeoutMinutes = req.IdleTimeoutMinutes
		}
		if req.ScreencastQuality > 0 {
			h.cfg.Ocode.Browser.ScreencastQuality = req.ScreencastQuality
		}
		if req.HTREnabled != nil {
			h.cfg.Ocode.Browser.HTREnabled = *req.HTREnabled
		}
		if req.HTRExtensionPath != "" {
			h.cfg.Ocode.Browser.HTRExtensionPath = req.HTRExtensionPath
		}
		if req.HTRCliPath != "" {
			h.cfg.Ocode.Browser.HTRCliPath = req.HTRCliPath
		}
		if req.HTRPort != nil && *req.HTRPort > 0 {
			h.cfg.Ocode.Browser.HTRPort = *req.HTRPort
		}
		if req.HTRSocketPath != "" {
			h.cfg.Ocode.Browser.HTRSocketPath = req.HTRSocketPath
		}
		if req.HTRNativeHostName != "" {
			h.cfg.Ocode.Browser.HTRNativeHostName = req.HTRNativeHostName
		}
		htrEnabled = h.cfg.Ocode.Browser.HTREnabled
		htrPort = h.cfg.Ocode.Browser.HTRPort
	}
	h.mu.Unlock()
	// Live-apply the enable toggle: enabling starts the managed daemon now and
	// disabling stops it, instead of waiting for the next ocode restart.
	// The config is saved either way; a start/stop failure is reported in
	// htr_error (HTTP 200) so the caller can show the reason inline.
	htrError := ""
	if req.HTREnabled != nil {
		var st htrStatusResponse
		if *req.HTREnabled {
			st = h.startManagedHTR()
		} else {
			st = h.stopManagedHTR()
		}
		htrError = st.Error
		if htrError != "" {
			log.Printf("[config] browser PUT htr_enabled=%v live-apply failed: %s", *req.HTREnabled, htrError)
		}
	}
	resp := map[string]any{
		"chrome_path":          req.ChromePath,
		"idle_timeout_minutes": req.IdleTimeoutMinutes,
		"screencast_quality":   config.NormalizeScreencastQuality(req.ScreencastQuality),
		"htr_enabled":          htrEnabled,
		"htr_port":             htrPort,
		"htr_socket_path":      req.HTRSocketPath,
		"htr_native_host_name": req.HTRNativeHostName,
	}
	if htrError != "" {
		resp["htr_error"] = htrError
	}
	writeJSON(w, http.StatusOK, resp)
}

// HTR daemon lifecycle seams, overridable in tests so the suite never resolves
// assets, probes a real port, or spawns an htrcli process.
var (
	ensureHTRServeFn  = cdp.EnsureHTRServe
	stopHTRServeFn    = cdp.StopHTRServe
	htrDaemonStatusFn = cdp.HTRDaemonStatus
	listHTRTabsFn     = cdp.ListHTRTabs
	htrOptionsFn      = resolveManagedHTROptions
	htrProvenanceFn   = cdp.HTRProvenanceFor
)

// htrStatusResponse is the settings-UI snapshot of the managed daemon.
type htrStatusResponse struct {
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Managed bool   `json:"managed"`
	Addr    string `json:"addr"`
	Port    int    `json:"port"`
	Socket  string `json:"socket"`
	Binary  string `json:"binary"`
	// Mode is "shared" when the daemon is htrcli's own singleton, "private" for
	// the legacy ocode-managed one, and "" when HTR is off entirely.
	Mode string `json:"mode"`
	// AdoptOnly reports that ocode may use this daemon but must never start
	// one. It is the reason Start can be impossible, so the UI has to say so
	// instead of offering a button that cannot succeed.
	AdoptOnly bool `json:"adopt_only"`
	// Notice explains adopt-only in the user's terms — which file to fix, or
	// which command to run themselves. It is information, not a failure, so it
	// is kept separate from Error.
	Notice      string `json:"notice"`
	TokenSource string `json:"token_source"`
	ConfigPath  string `json:"config_path"`
	// DaemonPID is the live daemon's pid from ocode's owner marker, or 0 when
	// no running daemon is recorded. It is 0 whenever Running is false.
	DaemonPID int `json:"daemon_pid"`
	// StartedByOcode is true only when THIS process may stop the daemon: it
	// reports cdp's stop entitlement, not merely that a marker exists. The UI
	// must gate its Stop button on it, because ocode refuses to stop a daemon it
	// did not spawn and a button that appears to work and silently does
	// nothing is the failure mode worth avoiding.
	StartedByOcode bool   `json:"started_by_ocode"`
	Error          string `json:"error,omitempty"`
	// Stopped is nil unless this body came from a stop attempt, so a plain
	// status never implies a stop was tried. false is a refusal, not a failure
	// — see Reason.
	Stopped *bool  `json:"stopped,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// htrBrowserConfig copies the HTR-relevant browser config under the handler
// lock, falling back to canonical defaults when no config is loaded.
func (h *Handler) htrBrowserConfig() config.BrowserConfig {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cfg == nil {
		return config.DefaultBrowserConfig()
	}
	return h.cfg.Ocode.Browser
}

// htrStatus builds the API snapshot from the persisted config plus a live probe.
func (h *Handler) htrStatus(errMsg string) htrStatusResponse {
	return h.htrStatusFor(h.resolveHTRShared(), errMsg)
}

// resolveHTRShared resolves the shared-daemon descriptor for the persisted
// config. It is the same resolution StartBrowse performs, so the settings UI
// reports the coordinates ocode would actually use rather than the legacy ones.
func (h *Handler) resolveHTRShared() cdp.SharedDaemon {
	bcfg := h.htrBrowserConfig()
	return cdp.ResolveSharedDaemon(cdp.HTRSharedInput{
		Token:        bcfg.HTRToken,
		Shared:       bcfg.HTRShared,
		LegacyPort:   bcfg.HTRPort,
		LegacySocket: bcfg.HTRSocketPath,
	})
}

// htrStatusFor is htrStatus with the resolved shared descriptor passed in, so a
// caller that already holds one (startManagedHTR, via the htrOptionsFn seam)
// does not resolve a second time and risk reporting a different answer than the
// one it acted on. The descriptor is the sole source of the provenance fields;
// the bearer token it may carry is never copied into the response.
//
// The probe targets shared.Port/shared.Socket, NOT the configured
// browser.htr_port. startManagedHTR starts the daemon through resolveManagedHTROptions,
// which overwrites those two fields with the resolved values (3845 by default in
// shared mode), so probing the configured port reported a daemon that was never
// there: Settings showed Stopped against a live shared daemon, and the provenance
// lookup read the wrong marker. In private mode the resolver echoes the legacy
// values verbatim, so this is behaviour-preserving there.
func (h *Handler) htrStatusFor(shared cdp.SharedDaemon, errMsg string) htrStatusResponse {
	bcfg := h.htrBrowserConfig()
	info := htrDaemonStatusFn(shared.Port, shared.Socket, shared.Token)
	// Provenance is only meaningful for a live daemon: a marker whose pid is
	// gone names a process that no longer exists, and echoing its number would
	// read as a running daemon. Gating on Running also keeps the settings poll
	// cheap when nothing is up — the common case — since the entitlement check
	// costs a liveness probe and a bearer-protected health probe.
	var prov cdp.HTRProvenance
	if info.Running {
		prov = htrProvenanceFn(shared.Port)
	}
	st := htrStatusResponse{
		Enabled:        bcfg.HTREnabled,
		Running:        info.Running,
		Managed:        info.Managed,
		Addr:           info.Addr,
		Port:           info.Port,
		Socket:         info.Socket,
		Binary:         info.Binary,
		Mode:           shared.Mode,
		AdoptOnly:      shared.AdoptOnly,
		TokenSource:    shared.TokenSource,
		ConfigPath:     shared.ConfigPath,
		DaemonPID:      prov.DaemonPID,
		StartedByOcode: prov.StartedByOcode,
		Error:          errMsg,
	}
	if shared.AdoptOnly {
		st.Notice = adoptOnlyNotice(shared)
	}
	return st
}

// adoptOnlyNotice prefers the resolver's own wording, which names the specific
// thing that is wrong, and falls back to the action only the user can take.
// Either way it names `htrcli serve`: an adopt-only config is not a failure
// ocode can retry its way out of.
func adoptOnlyNotice(shared cdp.SharedDaemon) string {
	if shared.Notice != "" {
		return shared.Notice
	}
	where := shared.ConfigPath
	if where == "" {
		where = "htrcli's config"
	}
	return "ocode is configured to adopt the shared htrcli daemon and never start one. " +
		"Start `htrcli serve` yourself, or fix " + where + " and retry."
}

func (h *Handler) setHTREnabledInMemory(enabled bool) {
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.Browser.HTREnabled = enabled
	}
	h.mu.Unlock()
}

// startManagedHTR resolves the managed options and ensures exactly one daemon
// is running, reusing a healthy existing instance. It returns the resulting
// status with any failure message in Error.
func (h *Handler) startManagedHTR() htrStatusResponse {
	bcfg := h.htrBrowserConfig()
	opts, notice := htrOptionsFn(bcfg)
	if notice != "" {
		return h.htrStatusFor(opts.Shared, notice)
	}
	// Adopt-only is deliberately NOT short-circuited here: EnsureHTRServe
	// adopts an already-running shared daemon before it refuses to start one,
	// and a settings panel that reported "stopped" for a daemon the user is
	// happily running would be wrong. The refusal comes back as an error, and
	// htrStatusFor's Notice says the same thing without an error.
	if _, err := ensureHTRServeFn(h.procSup, opts, log.Default()); err != nil {
		return h.htrStatusFor(opts.Shared, "HTR automation is unavailable: "+err.Error())
	}
	return h.htrStatusFor(opts.Shared, "")
}

// stopManagedHTR stops the managed daemon recorded for the configured port. A
// daemon ocode did not spawn — another instance's, an adopted one, or the
// user's own `htrcli serve` — survives, and that is reported as stopped:false
// with a reason rather than as an error: the request was understood and the
// refusal is the contract (see cdp.StopHTRServe). The UI gates its Stop button
// on started_by_ocode so a user rarely gets here, but a direct API caller must
// still be told the truth instead of inferring success from a 200.
//
// The port is the RESOLVED one, not browser.htr_port, for the same reason
// htrStatusFor probes shared.Port: stop had to target the daemon startManagedHTR
// actually launched, or a shared daemon survived its own Stop and the caller was
// told stopped:true. The descriptor is resolved once and reused for the status
// so the stop and the reported state cannot disagree.
func (h *Handler) stopManagedHTR() htrStatusResponse {
	shared := h.resolveHTRShared()
	res, err := stopHTRServeFn(h.procSup, shared.Port, log.Default())
	if err != nil {
		return h.htrStatusFor(shared, "failed to stop HTR daemon: "+err.Error())
	}
	// The stop result, not a fresh probe, decides stopped: a refusal is exactly
	// the case where the daemon is still up but a later probe might race.
	stopped := !res.Running
	st := h.htrStatusFor(shared, "")
	st.Stopped = &stopped
	if !stopped {
		st.Reason = "left running: ocode only stops a daemon it started itself, so this one " +
			"belongs to another ocode instance or to your own `htrcli serve`."
	}
	return st
}

// HandleGetHTRStatus reports the managed `htrcli serve` daemon (enabled flag +
// live status). It never starts or stops anything.
func (h *Handler) HandleGetHTRStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.htrStatus(""))
}

// HandleStartHTR enables HTR in the persisted config and guarantees a single
// managed daemon is running. Failures are reported in the status body (HTTP
// 200) so the UI keeps the status fields and can show the reason inline.
func (h *Handler) HandleStartHTR(w http.ResponseWriter, r *http.Request) {
	if err := config.SaveOcodeHTRConfig(true, "", "", 0); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save htr config: "+err.Error())
		return
	}
	h.setHTREnabledInMemory(true)
	writeJSON(w, http.StatusOK, h.startManagedHTR())
}

// HandleStopHTR disables HTR in the persisted config and stops the managed
// daemon. Stopping an already-stopped daemon succeeds.
func (h *Handler) HandleStopHTR(w http.ResponseWriter, r *http.Request) {
	if err := config.SaveOcodeHTRConfig(false, "", "", 0); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save htr config: "+err.Error())
		return
	}
	h.setHTREnabledInMemory(false)
	writeJSON(w, http.StatusOK, h.stopManagedHTR())
}

// HandleListHTRTabs lists the browser tabs connected to the managed daemon.
// A failure (daemon not running, query error) returns an empty list plus the
// reason at HTTP 200 so the settings UI renders it inline.
//
// The daemon is queried on the RESOLVED port, for the same reason stop and
// status are: in shared mode the daemon listens on htrcli's port (3845), so
// querying browser.htr_port asked a port nothing was serving and "List tabs"
// always reported an error against a perfectly healthy daemon.
func (h *Handler) HandleListHTRTabs(w http.ResponseWriter, r *http.Request) {
	shared := h.resolveHTRShared()
	tabs, err := listHTRTabsFn(shared.Port, shared.Token)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"tabs": []cdp.HTRTab{}, "error": err.Error()})
		return
	}
	if tabs == nil {
		tabs = []cdp.HTRTab{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tabs": tabs})
}

// HandleGetFeaturesConfig reports the memory/doc-prompt/suggested-responses/
// communication-style feature toggles.
func (h *Handler) HandleGetFeaturesConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	mem, doc, sugg, style, pref := false, false, false, false, false
	if h.cfg != nil {
		mem = h.cfg.Ocode.MemoryEnabled
		doc = h.cfg.Ocode.DocPromptEnabled
		sugg = h.cfg.Ocode.SuggestedResponsesEnabled
		style = h.cfg.Ocode.CommunicationStyleEnabled
		pref = h.cfg.Ocode.PreferenceMemoryEnabled
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"memory_enabled":              mem,
		"doc_prompt_enabled":          doc,
		"suggested_responses_enabled": sugg,
		"communication_style_enabled": style,
		"preference_memory_enabled":   pref,
	})
}

// HandleSetFeaturesConfig persists the memory/doc-prompt/suggested-responses/
// communication-style feature toggles.
func (h *Handler) HandleSetFeaturesConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MemoryEnabled    bool `json:"memory_enabled"`
		DocPromptEnabled bool `json:"doc_prompt_enabled"`
		// The suggested-responses and communication-style toggles are OPTIONAL
		// in the request body: a caller that does not know about them (an older
		// client, or the /mem and /docs slash commands) omits the key, and the
		// stored value is kept. A plain bool would decode an absent key as false
		// and silently turn the feature off.
		SuggestedResponsesEnabled *bool `json:"suggested_responses_enabled"`
		CommunicationStyleEnabled *bool `json:"communication_style_enabled"`
		// The preference-memory toggle is optional for the same reason.
		PreferenceMemoryEnabled *bool `json:"preference_memory_enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// The merge of omitted optional keys against the stored values happens
	// inside SaveOcodeFeatures' config lock, so a concurrent writer cannot
	// slip a stale value in between a read here and the save.
	saved, err := config.SaveOcodeFeatures(config.OcodeFeaturesUpdate{
		MemoryEnabled:             &req.MemoryEnabled,
		DocPromptEnabled:          &req.DocPromptEnabled,
		SuggestedResponsesEnabled: req.SuggestedResponsesEnabled,
		CommunicationStyleEnabled: req.CommunicationStyleEnabled,
		PreferenceMemoryEnabled:   req.PreferenceMemoryEnabled,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.MemoryEnabled = saved.Memory
		h.cfg.Ocode.DocPromptEnabled = saved.DocPrompt
		h.cfg.Ocode.SuggestedResponsesEnabled = saved.SuggestedResponses
		h.cfg.Ocode.CommunicationStyleEnabled = saved.CommunicationStyle
		h.cfg.Ocode.PreferenceMemoryEnabled = saved.PreferenceMemory
	}
	h.mu.Unlock()
	// The suggested-responses and communication-style toggles are baked into the
	// agent's cached system prompt, so a resident agent must be rebuilt for them
	// to take effect. The rebuild is deferred while a turn is active (see
	// rebuildAgentForPreferenceChange) so in-flight work keeps its agent.
	h.rebuildAgentsForFeatureChange("prompt feature toggles")
	writeJSON(w, http.StatusOK, map[string]any{
		"memory_enabled":              saved.Memory,
		"doc_prompt_enabled":          saved.DocPrompt,
		"suggested_responses_enabled": saved.SuggestedResponses,
		"communication_style_enabled": saved.CommunicationStyle,
		"preference_memory_enabled":   saved.PreferenceMemory,
	})
}

type chatVerbosityResponse struct {
	Preset    string                        `json:"preset"`
	Overrides config.ChatVerbosityOverrides `json:"overrides"`
}

// HandleGetChatVerbosityConfig reports the shared web/desktop presentation
// policy. The client resolves the effective renderer modes locally.
func (h *Handler) HandleGetChatVerbosityConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.ChatVerbosityConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.ChatVerbosity
	}
	h.mu.Unlock()

	normalized := config.NormalizeChatVerbosityConfig(cfg)
	if err := normalized.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, chatVerbosityResponse{
		Preset:    normalized.Preset,
		Overrides: normalized.Overrides,
	})
}

// HandleSetChatVerbosityConfig validates and persists the shared presentation
// policy. The event payload is diagnostic only; clients re-fetch the local
// config because the unified bus envelope has no host identity.
func (h *Handler) HandleSetChatVerbosityConfig(w http.ResponseWriter, r *http.Request) {
	var req config.ChatVerbosityConfig
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	normalized := config.NormalizeChatVerbosityConfig(req)
	if err := normalized.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := config.SaveOcodeChatVerbosity(normalized); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save chat verbosity config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.ChatVerbosity = normalized
	}
	h.mu.Unlock()
	h.bus.Publish("chat_verbosity_changed", "", "", map[string]any{
		"config": normalized,
	})
	writeJSON(w, http.StatusOK, chatVerbosityResponse{
		Preset:    normalized.Preset,
		Overrides: normalized.Overrides,
	})
}

// HandleGetProfileDebugConfig reports the profile debug toggle.
func (h *Handler) HandleGetProfileDebugConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	enabled := false
	if h.cfg != nil {
		enabled = h.cfg.Ocode.ProfileDebug
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"profile_debug": enabled,
	})
}

// HandleSetProfileDebugConfig persists the profile debug toggle.
func (h *Handler) HandleSetProfileDebugConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProfileDebug bool `json:"profile_debug"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveProfileDebug(req.ProfileDebug); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.ProfileDebug = req.ProfileDebug
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"profile_debug": req.ProfileDebug,
	})
}

// HandleGetPluginsEnabledConfig reports the opt-in builtin tool gates.
func (h *Handler) HandleGetPluginsEnabledConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	cfg := config.PluginsConfig{}
	if h.cfg != nil {
		cfg = h.cfg.Ocode.Plugins
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, cfg)
}

// HandleSetPluginsEnabledConfig persists the opt-in builtin tool gates.
func (h *Handler) HandleSetPluginsEnabledConfig(w http.ResponseWriter, r *http.Request) {
	var req config.PluginsConfig
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveOcodePluginsConfig(req); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.Plugins = req
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, req)
}

// HandleGetLocalModelsConfig reports the registered local model instances. It
// reads disk, not the in-memory mirror: the Models view writes the config
// without going through this handler, so the mirror can be stale, and a web
// client PUTs back whatever this returns.
func (h *Handler) HandleGetLocalModelsConfig(w http.ResponseWriter, r *http.Request) {
	models, err := config.LocalModelConfigs()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read local models config: "+err.Error())
		return
	}
	if models == nil {
		models = map[string]config.LocalModelConfig{}
	}
	writeJSON(w, http.StatusOK, models)
}

// HandleSetLocalModelsConfig persists the registered local model instances.
func (h *Handler) HandleSetLocalModelsConfig(w http.ResponseWriter, r *http.Request) {
	req := map[string]config.LocalModelConfig{}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// saved carries the ports as persisted (a caller-supplied port is ignored),
	// so the in-memory mirror and the response match what is on disk.
	saved, err := config.SaveOcodeLocalModels(req)
	if err != nil {
		// A dropped model whose server still runs is a conflict, not a disk failure.
		// Nothing was written, so the caller can stop the server and retry.
		if errors.Is(err, config.ErrLocalModelPortInUse) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.LocalModels = saved
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, saved)
}

// HandleSetLocalModelEnabled flips the enabled flag of one registered local
// model: POST {"id": "...", "enabled": bool}. Only that flag changes on disk.
// It replies with the whole map as saved, like the PUT, and the in-memory
// mirror adopts it.
func (h *Handler) HandleSetLocalModelEnabled(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      string `json:"id"`
		Enabled *bool  `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.ID == "" || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "id and enabled are required")
		return
	}
	saved, err := config.SetLocalModelEnabled(req.ID, *req.Enabled)
	if errors.Is(err, config.ErrLocalModelNotRegistered) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.LocalModels = saved
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, saved)
}

// HandleSetMaskAdvanced persists the advanced redaction fields
// (base_url, fail_mode, allow_remote_tier2, custom_words). The deprecated
// skip_llm_if_clean flag is intentionally not writable here; it is derived
// from Mode via ResolveRedactionMode.
func (h *Handler) HandleSetMaskAdvanced(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BaseURL          string    `json:"base_url"`
		FailMode         string    `json:"fail_mode"`
		AllowRemoteTier2 bool      `json:"allow_remote_tier2"`
		CustomWords      []string  `json:"custom_words"`
		PIICategories    *[]string `json:"pii_categories"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.FailMode != "" && req.FailMode != "block" && req.FailMode != "warn" {
		writeError(w, http.StatusBadRequest, "fail_mode must be \"block\" or \"warn\"")
		return
	}
	if req.PIICategories != nil {
		if err := config.ValidatePIICategories(*req.PIICategories); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	// Build the next redaction config and persist it BEFORE taking h.mu. The
	// save is a cross-process read-modify-write that can wait ~5s on a
	// contended config lock, and h.mu is the map lock every session send and
	// run-state poll takes. Holding it across the save froze the whole server
	// behind one Settings PUT (same rule as HandleSetCompactConfig).
	h.mu.Lock()
	if h.cfg == nil {
		h.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "config not loaded")
		return
	}
	next := h.cfg.Ocode.Security.Redaction
	h.mu.Unlock()

	next.BaseURL = req.BaseURL
	if req.FailMode != "" {
		next.FailMode = req.FailMode
	}
	next.AllowRemoteTier2 = req.AllowRemoteTier2
	next.CustomWords = req.CustomWords
	if req.PIICategories != nil {
		next.PIICategories = *req.PIICategories
	}
	if err := config.ValidatePIICategories(next.PIICategories); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := saveSecurityRedactionPatch(func(rc *config.RedactionConfig) {
		rc.BaseURL = next.BaseURL
		if req.FailMode != "" {
			rc.FailMode = next.FailMode
		}
		rc.AllowRemoteTier2 = next.AllowRemoteTier2
		rc.CustomWords = next.CustomWords
		if req.PIICategories != nil {
			rc.PIICategories = next.PIICategories
		}
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	h.mu.Lock()
	h.cfg.Ocode.Security.Redaction = next
	h.mu.Unlock()

	// Rebuild the tier-2 scanner for live sessions (e.g. a new base URL pointing
	// at a local model server) without restarting the server.
	h.applyRedactionToLiveSessions(next)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"base_url":           req.BaseURL,
		"fail_mode":          req.FailMode,
		"allow_remote_tier2": req.AllowRemoteTier2,
		"custom_words":       req.CustomWords,
		"pii_categories":     next.PIICategories,
	})
}

// buildRedactionScanner constructs the tier-2 LLM scanner for secret
// redaction from a RedactionConfig, mirroring the TUI's buildLLMScanner. It
// resolves the provider API key from the auth store and applies the local
// model rewrites (LM Studio prefix strip, /localmodel manifest serve id).
// Returns nil when no usable scanner can be built (no model/base_url, a
// non-local endpoint without allow_remote_tier2, or an unresolvable local/*
// manifest).
func (h *Handler) buildRedactionScanner(rc config.RedactionConfig) *redact.LLMScanner {
	model := rc.Model
	if model == "" {
		return nil
	}
	baseURL := rc.BaseURL
	// "local" (/localmodel-managed) models are served on a port owned by the
	// instance manager, not a user-configured endpoint — resolve the live base
	// URL from the running server instead of a (possibly stale) persisted
	// base_url. discovery.LocalModelBaseURL returns "" when no live server
	// answers, which fails the tier-2 pass closed to regex tier-1.
	if strings.HasPrefix(model, "local/") {
		if live := discovery.LocalModelBaseURL(model); live != "" {
			baseURL = live
		} else if port, err := config.LocalModelPort(model); err == nil {
			baseURL = fmt.Sprintf("http://localhost:%d/v1", port)
		}
	} else if baseURL == "" {
		// Auto-detect the default base URL for known local providers when a model
		// is set but no explicit base_url was configured.
		if def := redact.DefaultRedactionBaseURL(model); def != "" {
			baseURL = def
		}
	}
	model = redact.NormalizeRedactionModelName(model, baseURL)
	if baseURL == "" || model == "" {
		return nil
	}
	if !rc.AllowRemoteTier2 && !redact.IsLocalEndpoint(baseURL) {
		return nil
	}

	var apiKey string
	if provider, _ := config.SplitProviderModel(model); provider != "" {
		if key := auth.ResolveKey(provider); key != "" {
			apiKey = key
		} else if cred, ok := auth.Get(provider); ok && cred.Key != "" {
			apiKey = cred.Key
		}
	}

	scannerModel := redact.ScannerRequestModelName(model)
	if strings.HasPrefix(model, "local/") {
		man, ok := discovery.ChatManifestForHost(model)
		if !ok {
			// Fail closed: a local/* id with no chat manifest for this host
			// cannot be served by the /localmodel lifecycle, so the base URL
			// is stale or the id was hand-typed. Skip tier-2 (regex tier-1
			// still applies).
			return nil
		}
		scannerModel = man.ExpectedServeID()
	}

	return redact.NewScanner(baseURL, scannerModel, rc.AllowRemoteTier2, apiKey)
}

// applyRedactionToAgent wires the current redaction configuration into a live
// agent: the tier-1 regex hook, the token registry, and the tier-2 LLM
// scanner. This mirrors the TUI's syncRedactionRuntime and makes the web/
// desktop server honour the same Security & Redaction settings the TUI does.
func (h *Handler) applyRedactionToAgent(ag *agent.Agent, rc config.RedactionConfig) {
	if ag == nil {
		return
	}
	cats, err := redact.ParsePIICategories(rc.PIICategories)
	if err != nil {
		// Config load/save validation should prevent this; fail closed to
		// secrets-only rather than applying a partial set.
		log.Printf("redaction: ignoring invalid PII categories %v: %v", rc.PIICategories, err)
		cats = nil
	}
	ag.SetRedactionPIICategories(cats)
	if !rc.Enabled {
		ag.SetRedactionEnabled(false)
		ag.SetRedactionRegistry(nil)
		ag.SetRedactionHook(nil)
		ag.SetRedactionScanner(nil)
		return
	}
	reg := redact.NewRegistry(redact.NewNonce())
	ag.SetRedactionEnabled(true)
	ag.SetRedactionRegistry(reg)
	ag.SetRedactionHook(redact.NetHookEnabled(reg))
	ag.SetRedactionScanner(h.buildRedactionScanner(rc))
}

// applyRedactionToLiveSessions re-applies the redaction configuration to every
// resident agent session so runtime changes made via the Settings UI take
// effect without restarting the server. The h.mu map lock is only held to
// snapshot the session ids; the per-session apply takes each as.mu.
func (h *Handler) applyRedactionToLiveSessions(rc config.RedactionConfig) {
	h.mu.Lock()
	ids := make([]string, 0, len(h.agents))
	for id := range h.agents {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	// The redaction setters are plain field writes the turn loop reads, so
	// they need as.mu — but runTurn holds as.mu for the whole turn, and this
	// runs inside the Settings save handler. Apply per session in the
	// background so the HTTP response never waits for a running turn; a
	// mid-turn session picks the change up as soon as its turn releases the
	// lock.
	for _, id := range ids {
		as := h.lookupAgentSession(id)
		if as == nil {
			continue
		}
		crashguard.Go(func() {
			as.mu.Lock()
			h.applyRedactionToAgent(as.agent, rc)
			as.mu.Unlock()
		})
	}
}

// applyLimitsToLiveSessions propagates max-step and max-concurrent limits to
// every resident agent session so runtime changes via the Settings UI take
// effect without restarting the server or waiting for the next bootstrap. The
// h.mu map lock is only held to snapshot ids. SetMaxSteps and SetMaxConcurrent
// are atomic, so no as.mu is taken: runTurn holds as.mu for the whole turn and
// a blocking Lock here froze the Settings save (and the desktop UI) until the
// running turn finished.
func (h *Handler) applyLimitsToLiveSessions(maxSteps, maxConcurrent, loopStuckThresholdMinutes int) {
	h.mu.Lock()
	ids := make([]string, 0, len(h.agents))
	for id := range h.agents {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	for _, id := range ids {
		as := h.lookupAgentSession(id)
		if as == nil || as.agent == nil {
			continue
		}
		as.agent.SetMaxSteps(maxSteps)
		as.agent.SetLoopStuckThresholdMinutes(loopStuckThresholdMinutes)
		if as.agent.Runs() != nil {
			as.agent.Runs().SetMaxConcurrent(maxConcurrent)
		}
	}
}

// HandleGetBackendConfig reports the backend URL configuration.
func (h *Handler) HandleGetBackendConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	backendURL := ""
	if h.cfg != nil {
		backendURL = h.cfg.Ocode.BackendURL
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"backend_url": backendURL,
	})
}

// HandleSetBackendConfig persists the backend URL configuration.
// Allowed values are empty (same-origin), http://localhost[:port], or
// http://127.0.0.1[:port] — local dev origins only.
func (h *Handler) HandleSetBackendConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BackendURL string `json:"backend_url"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	normalized, err := config.NormalizeBackendURL(req.BackendURL)
	if err != nil {
		// Migration hint: the legacy production hub URL is no longer valid for
		// backend_url — point the user at the dedicated sync_url setting.
		if errors.Is(err, config.ErrBackendURLIsHub) {
			writeError(w, http.StatusBadRequest,
				"backend_url no longer accepts the legacy hub URL; "+
					"the config/auth sync channel now uses the separate sync_url setting "+
					"(set via the Sync server field in Settings > Backend, or PUT /api/config/ocode/sync-url). "+
					"See release notes: backend_url is local-dev-only as of this version.")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := config.SaveBackendURL(normalized); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.BackendURL = normalized
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"backend_url": normalized,
	})
}

// HandleGetFakeAgentConfig reports the persisted and effective harness
// identity used for outbound LLM requests.
func (h *Handler) HandleGetFakeAgentConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	configured := config.DefaultFakeAgent
	if h.cfg != nil && h.cfg.Ocode.FakeAgent != "" {
		configured = h.cfg.Ocode.FakeAgent
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"fake_agent": configured,
		"active":     agent.ActiveHarness(),
		"options":    agent.HarnessNames(),
	})
}

// HandleSetFakeAgentConfig persists and immediately activates a harness
// identity. The change applies to all subsequent LLM requests in this
// process; existing agent clients do not need to be rebuilt.
func (h *Handler) HandleSetFakeAgentConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FakeAgent string `json:"fake_agent"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	normalized, err := config.NormalizeFakeAgent(req.FakeAgent)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := config.SaveFakeAgent(normalized); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	if _, err := agent.SetActiveHarness(normalized); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.FakeAgent = normalized
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"fake_agent": normalized,
		"active":     agent.ActiveHarness(),
		"options":    agent.HarnessNames(),
	})
}

func (h *Handler) HandleGetNetworkIP(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ip": network.GetIP()})
}

// autoShareResponse is the auto-share-on-start toggle plus what the server
// currently has exposed, so the Settings UI can show the live consequence of
// the flag instead of asking the user to trust it.
//
// `url` is the CACHED exposure (empty until the boot hook or the Share dialog
// starts one); `available` says whether tailscale could serve at all. Neither
// is required to render the toggle — the toggle works on a machine with no
// tailscale installed.
type autoShareResponse struct {
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Running   bool   `json:"running"`
	Kind      string `json:"kind,omitempty"`
	URL       string `json:"url,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// applyShareStatus copies the live exposure state into the response. The
// snapshot accessor is injected (never a *Server) and is side-effect free:
// reading config must never START an exposure.
func (h *Handler) applyShareStatus(resp *autoShareResponse) {
	if h.tailscaleShareSnapshot == nil {
		return
	}
	st := h.tailscaleShareSnapshot()
	resp.Available = st.Available
	resp.Running = st.Running
	resp.Kind = st.Kind
	resp.URL = st.URL
	resp.Hint = st.Hint
}

// HandleGetAutoShareConfig reports the auto-share toggle and the current
// exposure. Reading it never STARTS an exposure: this endpoint must stay safe
// to poll, or merely opening Settings would publish the instance — the exact
// surprise the opt-in default exists to prevent.
func (h *Handler) HandleGetAutoShareConfig(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	enabled := false
	if h.cfg != nil {
		enabled = h.cfg.Ocode.AutoShareOnStart
	}
	h.mu.Unlock()

	resp := autoShareResponse{Enabled: enabled}
	// Read the exposure without holding h.mu across any tailscale work (the
	// Handler mutex is a map lock, per the web-server locking rules). Access
	// goes through the injected accessor so this handler needs no Server ref.
	h.applyShareStatus(&resp)
	writeJSON(w, http.StatusOK, resp)
}

// HandleSetAutoShareConfig persists the auto-share toggle.
//
// Takes effect on the NEXT launch: the exposure is created at boot, and
// turning it off does not tear down a share that is already running (that is
// Shutdown's job, and the Share dialog's own reset flow). The response reports
// the stored value so the UI can echo exactly what was persisted.
func (h *Handler) HandleSetAutoShareConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := config.SaveAutoShareOnStart(req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config: "+err.Error())
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.AutoShareOnStart = req.Enabled
	}
	h.mu.Unlock()

	resp := autoShareResponse{Enabled: req.Enabled}
	h.applyShareStatus(&resp)
	writeJSON(w, http.StatusOK, resp)
}
