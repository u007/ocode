package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"sync"
	"time"
)

// Editor tabs live in the SPA, one set per browser window. Each window pushes
// its list of file tabs here so the open_tabs peer tool can report them. The
// store holds paths and flags only, never file contents, and only in memory.
// A window that stops pushing drops out after editorTabsMaxAge, which covers a
// background tab whose timers are throttled.
const (
	editorTabsMaxAge       = 150 * time.Second
	maxEditorTabsBody      = 64 << 10
	maxEditorTabsPerWindow = 200
	maxEditorWindows       = 64
	maxEditorPathBytes     = 4096
	maxEditorHostBytes     = 256
)

// viewerIDPattern is the charset of a window's viewer_id. It is a random id
// the SPA mints per window, so anything outside it is a bug or abuse.
var viewerIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// editorTabRecord is one open file tab. Host is set only for a remote project;
// the route drops those tabs, so they are never stored.
type editorTabRecord struct {
	Project string `json:"project"`
	Path    string `json:"path"`
	Host    string `json:"host,omitempty"`
	Active  bool   `json:"active"`
	Dirty   bool   `json:"dirty"`
}

// editorWindowState is the last tab list one window pushed.
type editorWindowState struct {
	Tabs       []editorTabRecord
	ReceivedAt time.Time
}

// editorTabsStore is the per-process set of windows. The zero value is ready
// to use.
type editorTabsStore struct {
	mu      sync.Mutex
	windows map[string]editorWindowState
}

// editorTabsPut is the body of PUT /api/editor-tabs.
type editorTabsPut struct {
	ViewerID string            `json:"viewer_id"`
	Tabs     []editorTabRecord `json:"tabs"`
}

// pruneLocked drops windows older than editorTabsMaxAge. s.mu must be held.
func (s *editorTabsStore) pruneLocked(now time.Time) {
	for id, st := range s.windows {
		if now.Sub(st.ReceivedAt) > editorTabsMaxAge {
			delete(s.windows, id)
		}
	}
}

// put records the tab list of one window. An empty list clears the window. A
// new window past maxEditorWindows evicts the stalest one.
func (s *editorTabsStore) put(viewerID string, tabs []editorTabRecord, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.windows == nil {
		s.windows = make(map[string]editorWindowState)
	}
	s.pruneLocked(now)
	if len(tabs) == 0 {
		delete(s.windows, viewerID)
		return
	}
	if _, known := s.windows[viewerID]; !known && len(s.windows) >= maxEditorWindows {
		stalest := ""
		for id, st := range s.windows {
			if stalest == "" || st.ReceivedAt.Before(s.windows[stalest].ReceivedAt) {
				stalest = id
			}
		}
		delete(s.windows, stalest)
	}
	s.windows[viewerID] = editorWindowState{Tabs: tabs, ReceivedAt: now}
}

// live returns a copy of the windows that are not expired.
func (s *editorTabsStore) live(now time.Time) map[string]editorWindowState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	out := make(map[string]editorWindowState, len(s.windows))
	for id, st := range s.windows {
		out[id] = st
	}
	return out
}

// HandlePutEditorTabs handles PUT /api/editor-tabs. The SPA pushes its file
// tabs on change and every 30 seconds. The body is checked before it is kept:
// a malformed id, a tab without a path, or more tabs than the cap is refused
// whole. A remote tab is dropped, not stored.
func (h *Handler) HandlePutEditorTabs(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxEditorTabsBody)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			writeError(w, http.StatusRequestEntityTooLarge, "editor tabs are larger than the 64 KB limit")
			return
		}
		slog.Warn("editor tabs: read body", "err", err)
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var put editorTabsPut
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&put); err != nil {
		writeError(w, http.StatusBadRequest, "invalid editor tabs body: "+err.Error())
		return
	}
	if !viewerIDPattern.MatchString(put.ViewerID) {
		writeError(w, http.StatusBadRequest, "viewer_id must be 1-64 of A-Z a-z 0-9 _ -")
		return
	}
	if put.Tabs == nil {
		writeError(w, http.StatusBadRequest, "tabs must be an array (empty clears this window)")
		return
	}
	if len(put.Tabs) > maxEditorTabsPerWindow {
		writeError(w, http.StatusBadRequest, "too many editor tabs")
		return
	}
	local := make([]editorTabRecord, 0, len(put.Tabs))
	for _, t := range put.Tabs {
		if t.Path == "" || len(t.Path) > maxEditorPathBytes || len(t.Project) > maxEditorPathBytes {
			writeError(w, http.StatusBadRequest, "each tab needs a path, and paths are at most 4096 bytes")
			return
		}
		if len(t.Host) > maxEditorHostBytes {
			writeError(w, http.StatusBadRequest, "host is too long")
			return
		}
		// A remote project's tabs belong to that host, not to this server.
		if t.Host == "" {
			local = append(local, t)
		}
	}
	h.editorTabs.put(put.ViewerID, local, time.Now())
	w.WriteHeader(http.StatusNoContent)
}
