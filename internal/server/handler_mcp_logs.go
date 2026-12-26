package server

import (
	"fmt"
	"log"
	"net/http"
	"strconv"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/mcplog"
)

// MCP traffic log list paging. The default is 50 rows and the maximum is 200.
const (
	mcpLogDefaultLimit = 50
	mcpLogMaxLimit     = 200
)

// HandleListMCPLogs serves GET /api/mcp-logs?q=&limit=&offset=. Rows are newest
// first. q matches case-insensitively across peer, method, tool, status, scopes,
// detail, error, transport and direction. limit defaults to 50 and is clamped to
// 200. A non-integer or non-positive limit, or a negative offset, is a 400.
func (h *Handler) HandleListMCPLogs(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit := mcpLogDefaultLimit
	if v := query.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		if n > mcpLogMaxLimit {
			n = mcpLogMaxLimit
		}
		limit = n
	}
	offset := 0
	if v := query.Get("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "offset must be a non-negative integer")
			return
		}
		offset = n
	}
	store, err := mcplog.Default()
	if err != nil {
		log.Printf("mcp logs: open: %v", err)
		writeError(w, http.StatusInternalServerError, "cannot open MCP log: "+err.Error())
		return
	}
	page, err := store.Search(query.Get("q"), limit, offset)
	if err != nil {
		log.Printf("mcp logs: search: %v", err)
		writeError(w, http.StatusInternalServerError, "cannot read MCP log: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": page.Entries,
		"total":   page.Total,
		"limit":   limit,
		"offset":  offset,
	})
}

// HandleGetMCPLogRetention serves GET /api/config/ocode/mcp-log-retention:
// {"days": n}. It reads the file fresh. A file that cannot be read is a 500.
func (h *Handler) HandleGetMCPLogRetention(w http.ResponseWriter, r *http.Request) {
	days, err := config.MCPLogRetentionDays()
	if err != nil {
		log.Printf("mcp log retention: read ocode config: %v", err)
		writeError(w, http.StatusInternalServerError, "cannot read ocode config: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"days": days})
}

// HandleSetMCPLogRetention serves PUT /api/config/ocode/mcp-log-retention with
// {"days": n}. A missing days or a value below 1 is a 400, so the stored value
// is never below 1. After the save, the log is pruned to the new window. A failed
// prune is logged, not returned: reads filter by the window anyway.
func (h *Handler) HandleSetMCPLogRetention(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Days *int `json:"days"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, `invalid body (want {"days": n})`)
		return
	}
	if req.Days == nil {
		writeError(w, http.StatusBadRequest, `"days" is required`)
		return
	}
	if *req.Days < 1 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf(`"days" must be at least 1, got %d`, *req.Days))
		return
	}
	if err := config.SaveMCPLogRetentionDays(*req.Days); err != nil {
		log.Printf("mcp log retention: save: %v", err)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("persist mcp log retention: %v", err))
		return
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.MCPLogRetentionDays = *req.Days
	}
	h.mu.Unlock()
	if store, err := mcplog.Default(); err != nil {
		log.Printf("mcp log retention: open for prune: %v", err)
	} else if _, err := store.Prune(); err != nil {
		log.Printf("mcp log retention: prune: %v", err)
	}
	writeJSON(w, http.StatusOK, map[string]int{"days": *req.Days})
}
