package server

import (
	"errors"
	"log"
	"net/http"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/mcpconnect"
)

// HandleListMCPClients serves GET /api/config/ocode/mcp-clients: one status
// row for each supported desktop app (Claude Desktop, ChatGPT Desktop, Gemini
// Desktop) plus whether the matching ocode executable exists.
func (h *Handler) HandleListMCPClients(w http.ResponseWriter, r *http.Request) {
	command, err := mcpconnect.OcodeCommand()
	clients := mcpconnect.List(command)
	if err != nil {
		for i := range clients {
			clients[i].Available = false
			clients[i].Connected = false
			clients[i].Detail = err.Error()
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"clients": clients})
}

// HandleConnectMCPClient serves
// POST /api/config/ocode/mcp-clients/{client}/connect. It refuses while the
// MCP access toggle is off and checks that setting on every call, not only in
// the Settings UI.
func (h *Handler) HandleConnectMCPClient(w http.ResponseWriter, r *http.Request) {
	enabled, err := config.MCPAccessEnabled()
	if err != nil {
		log.Printf("mcp clients: read access toggle: %v", err)
		writeError(w, http.StatusInternalServerError, "cannot read ocode config: "+err.Error())
		return
	}
	if !enabled {
		writeError(w, http.StatusConflict, config.MCPAccessOffMessage)
		return
	}
	command, err := mcpconnect.OcodeCommand()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	clientID := r.PathValue("client")
	res, err := mcpconnect.Connect(clientID, command)
	if err != nil {
		if errors.Is(err, mcpconnect.ErrUnknownClient) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		log.Printf("mcp clients: connect %s: %v", clientID, err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleListMCPClients refuses on a `serve --remote` host: the desktop apps
// live on the user's own machine, so writing config on the remote host would
// configure nothing the user can see.
func (s *Server) handleListMCPClients(w http.ResponseWriter, r *http.Request) {
	if s.remoteMode {
		writeError(w, http.StatusConflict, "MCP desktop connections must be configured on the machine running ocode, not a remote server")
		return
	}
	s.handler.HandleListMCPClients(w, r)
}

func (s *Server) handleConnectMCPClient(w http.ResponseWriter, r *http.Request) {
	if s.remoteMode {
		writeError(w, http.StatusConflict, "MCP desktop connections must be configured on the machine running ocode, not a remote server")
		return
	}
	s.handler.HandleConnectMCPClient(w, r)
}
