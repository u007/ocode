package server

import (
	"fmt"
	"log"
	"net/http"

	"github.com/u007/ocode/internal/config"
)

// HandleGetMCPAccessConfig serves GET /api/config/ocode/mcp-access:
// {"enabled": true|false}. It reads the file fresh, so the answer is the stored
// value rather than a copy that another process may have changed. A file that
// cannot be read is a 500, never enabled.
func (h *Handler) HandleGetMCPAccessConfig(w http.ResponseWriter, r *http.Request) {
	enabled, err := config.MCPAccessEnabled()
	if err != nil {
		log.Printf("mcp access: read ocode config: %v", err)
		writeError(w, http.StatusInternalServerError, "cannot read ocode config: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": enabled})
}

// HandleSetMCPAccessConfig serves PUT /api/config/ocode/mcp-access with
// {"enabled": true|false}. A body without the key is rejected, so a malformed
// request cannot silently switch outside access on or off.
func (h *Handler) HandleSetMCPAccessConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := readBodyJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, `invalid body (want {"enabled": true|false})`)
		return
	}
	if err := config.SaveMCPAccessEnabled(*req.Enabled); err != nil {
		log.Printf("mcp access: save: %v", err)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("persist mcp access: %v", err))
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.MCPAccessEnabled = *req.Enabled
	}
	h.mu.Unlock()
	h.syncMCPCloudRelay()
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": *req.Enabled})
}
