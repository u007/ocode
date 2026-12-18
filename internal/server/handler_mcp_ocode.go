package server

import (
	"fmt"
	"log"
	"net/http"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/mcpconnect"
)

// ocodeMCPName is the name under which ocode's own stdio MCP server
// (`ocode mcp serve`) is installed in ocode's own MCP config, so ocode's own
// agent (desktop app, web UI, TUI) can use ocode's MCP tools as a client of
// itself.
const ocodeMCPName = "ocode"

// ocodeMCPPRET builds the MCP entry the connect flow installs: ocode's own stdio
// MCP server, enabled, resolving the ocode binary the same way desktop AI apps
// do (internal/mcpconnect). It returns an error when the ocode binary cannot be
// resolved; callers must not silently fall back to a bare "ocode" on PATH.
func ocodeMCPPRET() (config.MCPConfig, error) {
	command, err := mcpconnect.OcodeCommand()
	if err != nil {
		return config.MCPConfig{}, err
	}
	return config.MCPConfig{
		Type:    "local",
		Command: []string{command, "mcp", "serve"},
		Enabled: true,
		Timeout: 5000,
	}, nil
}

// mergeOcodeMCP keeps the fields a user owns (timeout, extra environment) and
// takes the server type, command and binary from the preset. Connect is the
// canonical installer for this entry, so a stale or half-configured value cannot
// survive it.
func mergeOcodeMCP(existing config.MCPConfig) (config.MCPConfig, error) {
	preset, err := ocodeMCPPRET()
	if err != nil {
		return config.MCPConfig{}, err
	}
	if existing.Timeout > 0 {
		preset.Timeout = existing.Timeout
	}
	if len(existing.Environment) > 0 {
		preset.Environment = existing.Environment
	}
	return preset, nil
}

// installOcodeMCP writes the canonical preset (merged with user-owned fields),
// enables it, and mirrors the result into the live config. It always saves: a
// placeholder or half-configured entry must not block the flow. It does NOT
// check the MCP access toggle; the caller (HandleConnectOcodeMCP) does that and
// refuses with 409 when access is off.
func (h *Handler) installOcodeMCP() (config.MCPConfig, error) {
	h.mu.Lock()
	cfg := h.cfg
	var existing config.MCPConfig
	if cfg != nil {
		existing, _ = cfg.MCP[ocodeMCPName]
	}
	h.mu.Unlock()

	if cfg == nil {
		return config.MCPConfig{}, fmt.Errorf("config not loaded")
	}

	preset, err := mergeOcodeMCP(existing)
	if err != nil {
		return config.MCPConfig{}, err
	}
	if err := config.SaveMCPServer(ocodeMCPName, preset); err != nil {
		return config.MCPConfig{}, err
	}

	h.mu.Lock()
	if h.cfg != nil {
		if h.cfg.MCP == nil {
			h.cfg.MCP = make(map[string]config.MCPConfig)
		}
		h.cfg.MCP[ocodeMCPName] = preset
	}
	h.mu.Unlock()
	return preset, nil
}

// HandleConnectOcodeMCP serves POST /api/mcp/ocode/connect: installs ocode's
// own stdio MCP server (`ocode mcp serve`) as an MCP server in ocode's config,
// so ocode's own agent (desktop app, web UI, TUI) can use ocode's MCP tools as
// a client of itself.
//
// MCP access must be on: `ocode mcp serve` refuses every `tools/call` when the
// `mcp_access_enabled` Setting is off, so connecting while access is off would
// leave the entry useless. Connect refuses (409) in that case and points the
// user at the Settings toggle instead of silently flipping it.
//
// Installing the entry is enough for it to take effect: the next MCP reload or
// session bootstrap spawns `ocode mcp serve` as a local MCP client and attaches
// its tools through the normal judged discovery path (per-server attach, never
// pinned into the base tool list, so prompt caches stay stable).
func (h *Handler) HandleConnectOcodeMCP(w http.ResponseWriter, r *http.Request) {
	enabled, err := config.MCPAccessEnabled()
	if err != nil {
		log.Printf("mcp ocode connect: read access toggle: %v", err)
		writeError(w, http.StatusInternalServerError, "cannot read ocode config: "+err.Error())
		return
	}
	if !enabled {
		writeError(w, http.StatusConflict, config.MCPAccessOffMessage)
		return
	}

	preset, err := h.installOcodeMCP()
	if err != nil {
		log.Printf("mcp ocode connect: install ocode self MCP: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to save MCP server config")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    ocodeMCPName,
		"type":    preset.Type,
		"enabled": preset.Enabled,
	})
}
