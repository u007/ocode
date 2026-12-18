package server

import (
	"log"
	"net/http"
	"strings"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/mcpcloud"
	ocodesync "github.com/u007/ocode/internal/sync"
)

// mcpCloudStatus is the Settings → MCP "Cloud connector" card payload. The
// public URL is device-scoped so the card names the exact target machine.
type mcpCloudStatus struct {
	Enabled    bool            `json:"enabled"`
	Available  bool            `json:"available"`
	DeviceID   string          `json:"device_id"`
	DeviceName string          `json:"device_name"`
	PublicURL  string          `json:"public_url,omitempty"`
	Relay      mcpcloud.Status `json:"relay"`
}

// HandleGetMCPCloudConfig serves GET /api/config/ocode/mcp-cloud.
func (h *Handler) HandleGetMCPCloudConfig(w http.ResponseWriter, r *http.Request) {
	status, err := h.mcpCloudStatus()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// HandleSetMCPCloudConfig serves PUT /api/config/ocode/mcp-cloud with
// {"enabled": true|false}. Enabling requires MCP access to be on and a sync
// login; it starts the outbound poll loop immediately.
func (h *Handler) HandleSetMCPCloudConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, `invalid body (want {"enabled": true|false})`)
		return
	}
	if *req.Enabled {
		enabled, err := config.MCPAccessEnabled()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "cannot read ocode config: "+err.Error())
			return
		}
		if !enabled {
			writeError(w, http.StatusConflict, config.MCPAccessOffMessage)
			return
		}
		_, loggedIn, err := ocodesync.LoadToken()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "load sync token: "+err.Error())
			return
		}
		if !loggedIn {
			writeError(w, http.StatusConflict, "not logged in to sync: sign in to sync before enabling the cloud connector")
			return
		}
	}
	if err := config.SaveMCPCloudEnabled(*req.Enabled); err != nil {
		log.Printf("mcp cloud: save setting: %v", err)
		writeError(w, http.StatusInternalServerError, "save cloud connector setting: "+err.Error())
		return
	}
	h.syncMCPCloudRelay()
	status, err := h.mcpCloudStatus()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *Handler) mcpCloudStatus() (mcpCloudStatus, error) {
	enabled, err := config.MCPCloudEnabled()
	if err != nil {
		return mcpCloudStatus{}, err
	}
	device, err := mcpcloud.LoadOrCreateDevice()
	if err != nil {
		return mcpCloudStatus{}, err
	}
	_, loggedIn, err := ocodesync.LoadToken()
	if err != nil {
		return mcpCloudStatus{}, err
	}
	cfg, err := config.Load()
	if err != nil {
		return mcpCloudStatus{}, err
	}
	base := strings.TrimRight(ocodesync.ResolveBaseURL(cfg.Ocode.SyncURL), "/")
	relay := mcpcloud.Status{DeviceID: device.ID, DeviceName: device.Name}
	if current := h.currentMCPCloudRelay(); current != nil {
		relay = current.Status()
	}
	return mcpCloudStatus{
		Enabled:    enabled,
		Available:  loggedIn,
		DeviceID:   device.ID,
		DeviceName: device.Name,
		PublicURL:  base + "/api/mcp/ocode/" + device.ID,
		Relay:      relay,
	}, nil
}

func (h *Handler) currentMCPCloudRelay() *mcpcloud.Relay {
	h.mcpCloudMu.Lock()
	defer h.mcpCloudMu.Unlock()
	return h.mcpCloud
}

// syncMCPCloudRelay starts or stops the outbound poll loop to match the stored
// toggle and sync login. Safe to call repeatedly (boot, login, logout, PUT).
func (h *Handler) syncMCPCloudRelay() {
	access, err := config.MCPAccessEnabled()
	if err != nil {
		log.Printf("mcp cloud: read access toggle: %v (relay stays off)", err)
		h.stopMCPCloudRelay()
		return
	}
	if !access {
		h.stopMCPCloudRelay()
		return
	}
	enabled, err := config.MCPCloudEnabled()
	if err != nil {
		log.Printf("mcp cloud: read toggle: %v (relay stays off)", err)
		h.stopMCPCloudRelay()
		return
	}
	if !enabled {
		h.stopMCPCloudRelay()
		return
	}
	_, loggedIn, err := ocodesync.LoadToken()
	if err != nil || !loggedIn {
		h.stopMCPCloudRelay()
		return
	}
	device, err := mcpcloud.LoadOrCreateDevice()
	if err != nil {
		log.Printf("mcp cloud: load device identity: %v", err)
		return
	}
	h.mcpCloudMu.Lock()
	relay := h.mcpCloud
	if relay == nil {
		relay = mcpcloud.New(mcpcloud.Config{Device: device})
		h.mcpCloud = relay
	}
	h.mcpCloudMu.Unlock()
	relay.Start()
}

func (h *Handler) stopMCPCloudRelay() {
	relay := h.currentMCPCloudRelay()
	if relay != nil {
		relay.Stop()
	}
}

// handleGetMCPCloudConfig refuses on a `serve --remote` host: the cloud
// connector belongs to the machine running the desktop/server app.
func (s *Server) handleGetMCPCloudConfig(w http.ResponseWriter, r *http.Request) {
	if s.remoteMode {
		writeError(w, http.StatusConflict, "cloud connector must be configured on the machine running ocode, not a remote server")
		return
	}
	s.handler.HandleGetMCPCloudConfig(w, r)
}

func (s *Server) handleSetMCPCloudConfig(w http.ResponseWriter, r *http.Request) {
	if s.remoteMode {
		writeError(w, http.StatusConflict, "cloud connector must be configured on the machine running ocode, not a remote server")
		return
	}
	s.handler.HandleSetMCPCloudConfig(w, r)
}
