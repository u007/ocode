package server

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tool"
)

// activeCwdMetadataKey (agent_session.go) is the one stored record of a chat's
// working folder. The project root is never changed by it: the folder is only
// the agent's cwd, and it lives in the session's metadata beside the entry.

// validateActiveCwd checks a requested working folder against the chat's
// project root and returns the value to store. "" means the project root and
// is returned as "". The folder must be an absolute, existing directory that
// resolves (symlinks included) inside projectRoot. A folder equal to the root
// is also "". The returned path keeps the caller's spelling (cleaned, not
// symlink-resolved), so a symlinked project keeps the path the user chose.
func validateActiveCwd(projectRoot, path string) (string, error) {
	if path == "" {
		return "", nil
	}
	expanded, err := projects.ExpandHome(path)
	if err != nil {
		return "", fmt.Errorf("expand folder path %q: %v", path, err)
	}
	if !filepath.IsAbs(expanded) {
		return "", fmt.Errorf("folder must be an absolute path: %q", path)
	}
	info, err := os.Stat(expanded)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("folder does not exist: %q", path)
		}
		return "", fmt.Errorf("check folder %q: %v", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a folder: %q", path)
	}
	if _, err := os.Stat(projectRoot); err != nil {
		return "", fmt.Errorf("project folder %q is not available: %v", projectRoot, err)
	}
	if !containedIn(expanded, projectRoot) {
		return "", fmt.Errorf("folder %q is outside the project %q", path, projectRoot)
	}
	if samePath(expanded, projectRoot) {
		return "", nil
	}
	return filepath.Clean(expanded), nil
}

// storedActiveCwd returns the chat's stored working folder: the registry entry
// when it carries one, else the persisted metadata (a restart, or the first
// build after one). A folder that is gone or not a directory is cleared from
// the entry and the metadata, and returned as dropped, so the chat runs in the
// project root instead of a missing directory. Any other stat error is logged
// and the folder is kept.
func (h *Handler) storedActiveCwd(sessionID, projectRoot string, md map[string]any) (cwd, dropped string) {
	if e, ok := h.sessions.SnapshotEntry(sessionID); ok {
		cwd = e.ActiveCwd
	}
	if cwd == "" {
		cwd, _ = md[activeCwdMetadataKey].(string)
	}
	if cwd == "" {
		return "", ""
	}
	info, err := os.Stat(cwd)
	switch {
	case err == nil && info.IsDir():
		h.sessions.SetActiveCwd(sessionID, cwd)
		return cwd, ""
	case err == nil || errors.Is(err, os.ErrNotExist):
		log.Printf("server: session %s: working folder %s is gone or not a directory; moving the chat back to the project root", sessionID, cwd)
		h.clearSessionActiveCwd(sessionID, projectRoot)
		return "", cwd
	default:
		log.Printf("server: session %s: stat working folder %s: %v; keeping it", sessionID, cwd, err)
		h.sessions.SetActiveCwd(sessionID, cwd)
		return cwd, ""
	}
}

// clearSessionActiveCwd returns the chat to the project root: the registry
// entry and the persisted metadata both drop the folder.
func (h *Handler) clearSessionActiveCwd(sessionID, projectRoot string) {
	h.sessions.SetActiveCwd(sessionID, "")
	if err := session.UpdateMetadataForDir(projectRoot, sessionID, func(md map[string]any) {
		delete(md, activeCwdMetadataKey)
	}); err != nil {
		log.Printf("server: clear active folder metadata for %s: %v", sessionID, err)
	}
}

// checkActiveCwdAtTurnStart runs before a turn appends anything. It returns the
// folder that vanished since the last turn ("" when none): either the build
// already dropped it (as.droppedActiveCwd, consumed here), or the resident
// entry points at a folder that is now gone, which is cleared here. A dropped
// folder also resets the Claude Code conversation (see
// resetClaudeCodeForMovedChat), so the reset lands before the turn runs. The
// caller holds as.mu.
func (h *Handler) checkActiveCwdAtTurnStart(sessionID string, as *agentSession) string {
	dropped := as.droppedActiveCwd
	as.droppedActiveCwd = ""
	e, ok := h.sessions.SnapshotEntry(sessionID)
	if ok && e.ActiveCwd != "" {
		info, err := os.Stat(e.ActiveCwd)
		switch {
		case err == nil && info.IsDir():
		case err == nil || errors.Is(err, os.ErrNotExist):
			log.Printf("server: session %s: working folder %s is gone or not a directory; moving the chat back to the project root", sessionID, e.ActiveCwd)
			h.clearSessionActiveCwd(sessionID, e.ProjectRoot)
			if as.agent != nil {
				as.agent.SetActiveCwd("")
			}
			dropped = e.ActiveCwd
		default:
			log.Printf("server: session %s: stat working folder %s: %v; keeping it", sessionID, e.ActiveCwd, err)
		}
	}
	if dropped != "" {
		h.resetClaudeCodeForMovedChat(sessionID, e.ProjectRoot, as)
	}
	return dropped
}

// resetClaudeCodeForMovedChat drops the Claude Code conversation of a chat whose
// working folder vanished. The CLI session id was created for the old folder;
// resuming it from the project root makes the CLI refuse, and the failure would
// repeat every turn because the id is never cleared. The reset clears the id in
// memory, and persistClaudeCodeRewind clears it on disk, so a restart keeps it
// cleared. A chat on another model only has its stored id reset: that id is
// what a later Claude Code turn would resume. Called once per drop, before the
// turn starts.
func (h *Handler) resetClaudeCodeForMovedChat(sessionID, projectRoot string, as *agentSession) {
	onClaudeCode := as != nil && as.agent != nil && as.agent.ResetClaudeCodeConversation()
	if projectRoot == "" {
		if onClaudeCode {
			log.Printf("server: session %s: reset Claude Code conversation after folder moved, but the chat has no project root; marker not persisted", sessionID)
		}
		return
	}
	// A stored CLI id is reset whatever model the chat is on now: the chat may
	// switch back to Claude Code later, and that turn would resume it.
	if err := session.UpdateMetadataForDir(projectRoot, sessionID, func(md map[string]any) {
		if id, _ := md[agent.ClaudeCodeSessionMetadataKey].(string); onClaudeCode || id != "" {
			agent.ArmClaudeCodeRewind(md)
		}
	}); err != nil {
		log.Printf("server: session %s: persist Claude Code rewind after folder moved: %v", sessionID, err)
	}
}

// persistClaudeCodeRewind arms the fresh-start marker on the stored session: it
// drops the captured CLI session id and sets the rewind marker, so the next
// Claude Code turn starts a fresh conversation. Shared by the rewind commit and
// the moved-folder reset; callers hold the session's turn lock.
func (h *Handler) persistClaudeCodeRewind(projectRoot, sessionID string) error {
	return session.UpdateMetadataForDir(projectRoot, sessionID, agent.ArmClaudeCodeRewind)
}

// sessionActiveCwd is the working folder the status snapshot reports: the
// registry entry, else the persisted metadata while no agent is resident (so
// the value is right after a restart, before the first turn). A resident agent
// is authoritative for an empty entry: that chat is at the project root, and
// the metadata is not read on every poll.
func (h *Handler) sessionActiveCwd(sessionID string) string {
	e, ok := h.sessions.SnapshotEntry(sessionID)
	if !ok {
		return ""
	}
	if e.ActiveCwd != "" {
		return e.ActiveCwd
	}
	if h.lookupAgentSession(sessionID) != nil {
		return ""
	}
	md, err := session.ReadMetadataForDir(e.ProjectRoot, sessionID)
	if err != nil {
		return ""
	}
	cwd, _ := md[activeCwdMetadataKey].(string)
	return cwd
}

// applySessionActiveCwdField stamps active_cwd on a status snapshot. CWD stays
// the project root; active_cwd is set only when the chat is in a subfolder.
func (h *Handler) applySessionActiveCwdField(snap *TUIStatus, sessionID string) {
	if sessionID == "" {
		return
	}
	snap.ActiveCwd = h.sessionActiveCwd(sessionID)
}

// agentRunsActive reports whether any run in reg, or in a nested sub-agent's
// registry, is still queued or running. Background agents are runs in the same
// registry, so they are covered too. visited guards a registry cycle.
func agentRunsActive(reg *agent.AgentRunRegistry, visited map[*agent.AgentRunRegistry]bool) bool {
	if reg == nil || visited[reg] {
		return false
	}
	visited[reg] = true
	for _, run := range reg.Snapshot() {
		if run.CurrentStatus().IsActive() {
			return true
		}
		if run.Sub != nil && agentRunsActive(run.Sub.Runs(), visited) {
			return true
		}
	}
	return false
}

// storedAskPending reports whether a chat with no resident agent has an
// unanswered permission or question ask in its stored tail round. Each ask is
// resolved by ToolID: an ask is answered when a later non-ask row of the same
// round carries its ID, and a later round is not reachable here because the
// round runs to the end of the transcript. A read error is returned, never
// taken as "no ask".
func storedAskPending(projectRoot, sessionID string) (bool, error) {
	round, err := session.RawTrailingRoundForDir(projectRoot, sessionID)
	if err != nil {
		return false, err
	}
	for i, m := range round {
		if m.Role != "tool" || !isStoredAskContent(m.Content) {
			continue
		}
		if !storedAskAnswered(round[i+1:], m.ToolID) {
			return true, nil
		}
	}
	return false, nil
}

// isStoredAskContent reports whether a stored tool row is an unresolved
// permission or question ask.
func isStoredAskContent(content string) bool {
	return strings.HasPrefix(content, tool.SentinelPermissionAsk) || isQuestionAsk(content)
}

// storedAskAnswered reports whether a later row of the round answers the ask
// with toolID: a non-ask tool row with the same non-empty ID.
func storedAskAnswered(later []agent.Message, toolID string) bool {
	if toolID == "" {
		return false
	}
	for _, m := range later {
		if m.Role == "tool" && m.ToolID == toolID && !isStoredAskContent(m.Content) {
			return true
		}
	}
	return false
}

// setSessionCwdRequest is the body of PUT /api/sessions/{id}/cwd. An empty path
// returns the chat to its project root.
type setSessionCwdRequest struct {
	Path string `json:"path"`
}

// setSessionCwdResponse is the reply to PUT /api/sessions/{id}/cwd. cwd is the
// effective working directory; active_cwd is "" at the project root.
type setSessionCwdResponse struct {
	Cwd       string `json:"cwd"`
	ActiveCwd string `json:"active_cwd"`
}

// HandleSetSessionCwd handles PUT /api/sessions/{id}/cwd. It moves a chat to a
// folder inside its project (or back to the root with an empty path). Refused
// with 409 while the chat cannot change folder safely: bridged to a TUI, a turn
// active, an ask waiting for an answer, a sub-agent still running, or a Claude
// Code model (its CLI session is tied to its folder).
func (h *Handler) HandleSetSessionCwd(w http.ResponseWriter, r *http.Request, id string) {
	if _, err := h.sessions.Resolve(id); err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	snap, ok := h.sessions.SnapshotEntry(id)
	if !ok {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	var req setSessionCwdRequest
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if rc := h.RCBridge(); rc != nil && rc.SessionID == snap.SessionID {
		writeError(w, http.StatusConflict, "this chat is attached to the TUI; change its folder there")
		return
	}
	cwd, err := validateActiveCwd(snap.ProjectRoot, req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if agent.IsClaudeCodeModel(h.effectiveSessionModel(snap.SessionID)) {
		writeError(w, http.StatusConflict, "Claude Code chats are tied to their folder; start a new chat there")
		return
	}
	if status, err := h.applySessionActiveCwd(snap.SessionID, snap.ProjectRoot, cwd); err != nil {
		writeError(w, status, err.Error())
		return
	}
	// Published after the turn lock is released: the status builders read the
	// agent and must not run under as.mu.
	h.pushSessionStatusSnapshot(snap.SessionID)
	effective := snap.ProjectRoot
	if cwd != "" {
		effective = cwd
	}
	writeJSON(w, http.StatusOK, setSessionCwdResponse{Cwd: effective, ActiveCwd: cwd})
}

// applySessionActiveCwd persists and applies a new working folder. Metadata is
// written first: a failed write returns 500 and changes nothing. A resident
// agent is updated under as.mu, taken with TryLock so a starting turn is
// refused (409) rather than raced.
func (h *Handler) applySessionActiveCwd(sessionID, projectRoot, cwd string) (int, error) {
	as := h.lookupAgentSession(sessionID)
	if as != nil {
		if !as.mu.TryLock() {
			return http.StatusConflict, errors.New("a turn is starting or running in this chat; change the folder when it finishes")
		}
		defer as.mu.Unlock()
	}
	if h.sessions.IsTurnActive(sessionID) {
		return http.StatusConflict, errors.New("a turn is running in this chat; change the folder when it finishes")
	}
	if as != nil {
		if h.sessionHasOutstandingAsk(as) {
			return http.StatusConflict, errors.New("a permission or question is waiting for an answer in this chat; answer it first")
		}
		if as.agent != nil && agentRunsActive(as.agent.Runs(), map[*agent.AgentRunRegistry]bool{}) {
			return http.StatusConflict, errors.New("a sub-agent or background agent is still running in this chat; wait for it to finish")
		}
	} else {
		pending, err := storedAskPending(projectRoot, sessionID)
		if err != nil {
			log.Printf("server: session %s: read stored transcript for the folder change: %v", sessionID, err)
			return http.StatusInternalServerError, fmt.Errorf("read stored transcript: %w", err)
		}
		if pending {
			return http.StatusConflict, errors.New("a permission or question is waiting for an answer in this chat; answer it first")
		}
	}
	// A stored CLI session belongs to the folder it was created in. A move drops
	// it in the same write, so switching back to Claude Code starts fresh rather
	// than resuming the old session from the new folder.
	var armed bool
	if err := session.UpdateMetadataForDir(projectRoot, sessionID, func(md map[string]any) {
		prev, _ := md[activeCwdMetadataKey].(string)
		if cwd == "" {
			delete(md, activeCwdMetadataKey)
		} else {
			md[activeCwdMetadataKey] = cwd
		}
		if id, _ := md[agent.ClaudeCodeSessionMetadataKey].(string); prev != cwd && id != "" {
			agent.ArmClaudeCodeRewind(md)
			armed = true
		}
	}); err != nil {
		return http.StatusInternalServerError, fmt.Errorf("save working folder: %w", err)
	}
	h.sessions.SetActiveCwd(sessionID, cwd)
	// Re-read after the write: a build that raced the start of this call is
	// still updated, and the entry is the source for any later build.
	if cur := h.lookupAgentSession(sessionID); cur != nil && cur.agent != nil {
		cur.agent.SetActiveCwd(cwd)
		if armed {
			// A resident agent can still hold the old id in memory. It would win
			// over the disk, so drop it with the marker.
			cur.agent.ResetClaudeCodeConversation()
		}
	}
	return http.StatusOK, nil
}
