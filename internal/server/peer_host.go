package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/peerctl"
)

// peerHost exposes this server's resident sessions on the peer control socket
// (internal/peerctl). A session bridged from the TUI (/rc) is left out: the
// TUI registers its own host for it, which drives the live TUI model.
type peerHost struct{ h *Handler }

// peerPauses holds the sessions an external agent paused, keyed by agentKey,
// valued by who paused them.
type peerPauses struct {
	mu sync.Mutex
	by map[string]string
}

// registerPeerHost adds this server to the process's peer socket. Failure is
// logged, never fatal: the socket is an extra control path, not the server.
func (h *Handler) registerPeerHost() func() {
	unregister, err := peerctl.Register(peerHost{h: h})
	if err != nil {
		log.Printf("serve: peer control socket unavailable: %v", err)
		return func() {}
	}
	return unregister
}

// peerPausedBy reports who paused id, or "" when it is not paused.
func (h *Handler) peerPausedBy(id string) string {
	h.peerPause.mu.Lock()
	defer h.peerPause.mu.Unlock()
	return h.peerPause.by[agentKey(id)]
}

func (h *Handler) setPeerPause(id, from string) {
	h.peerPause.mu.Lock()
	defer h.peerPause.mu.Unlock()
	if h.peerPause.by == nil {
		h.peerPause.by = map[string]string{}
	}
	h.peerPause.by[agentKey(id)] = from
}

// clearPeerPause resumes id and restarts its queue drain. It reports whether
// the session was paused.
func (h *Handler) clearPeerPause(id string) bool {
	h.peerPause.mu.Lock()
	_, was := h.peerPause.by[agentKey(id)]
	delete(h.peerPause.by, agentKey(id))
	h.peerPause.mu.Unlock()
	if was {
		h.broadcastEvent(SSEEvent{SessionID: id, Event: "peer_pause", Data: map[string]any{"paused": false}})
		if h.sessions.PendingCount(id) > 0 {
			h.scheduleQueueDrain(id)
		}
	}
	return was
}

// HandlePeerResume backs POST /api/sessions/{id}/peer-resume, the human's
// Resume on a session an external agent paused. It clears the pause the same
// way peerHost.Resume does, but a session that is not paused is a no-op
// success, not an error: a banner clicked after the pause already cleared
// should not fail.
func (h *Handler) HandlePeerResume(w http.ResponseWriter, r *http.Request, id string) {
	if _, err := h.sessions.Resolve(id); err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resumed": h.clearPeerPause(id)})
}

// HandlePeerPause backs POST /api/sessions/{id}/peer-pause, the remote half of
// peerHost.Pause: an external agent on another machine pauses a session on this
// host through the host's own server. The body is {"from": "<name>"}, checked
// with the same rule the peer socket applies. The socket is local only, so this
// route is the only way in from another host, and it sits behind the token.
func (h *Handler) HandlePeerPause(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		From string `json:"from"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, `body must be JSON {"from": "<name>"}`)
		return
	}
	if err := peerctl.ValidateFrom(body.From); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.pausePeerSession(id, body.From) {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paused": true})
}

// rekeyPeerPause moves a pause to the session's new id (/reset-id).
func (h *Handler) rekeyPeerPause(oldID, newID string) {
	h.peerPause.mu.Lock()
	defer h.peerPause.mu.Unlock()
	if by, ok := h.peerPause.by[agentKey(oldID)]; ok {
		delete(h.peerPause.by, agentKey(oldID))
		h.peerPause.by[agentKey(newID)] = by
	}
}

// humanSendResumes clears a peer pause when content is a direct send. A
// synthetic "[ocode:" row (job events, goal and pulse activation) is not a
// human turn and leaves the pause alone.
func (h *Handler) humanSendResumes(id, content string) {
	if content != "" && !strings.HasPrefix(content, "[ocode:") {
		h.clearPeerPause(id)
	}
}

// liveSessionIDs lists sessions with a resident agent, minus the TUI-bridged one.
func (h *Handler) liveSessionIDs() []string {
	h.mu.Lock()
	ids := make([]string, 0, len(h.agents))
	for k, as := range h.agents {
		if as != nil && as.agent != nil {
			ids = append(ids, k)
		}
	}
	rc := h.rc
	h.mu.Unlock()
	if rc == nil {
		return ids
	}
	out := ids[:0]
	for _, id := range ids {
		if agentKey(rc.SessionID) != id {
			out = append(out, id)
		}
	}
	return out
}

func (p peerHost) info(id string, detail bool) (peerctl.SessionInfo, error) {
	h := p.h
	as := h.lookupAgentSession(id)
	if as == nil || as.agent == nil {
		return peerctl.SessionInfo{}, fmt.Errorf("session %s is not live here", id)
	}
	c, err := h.sessionCommSnapshot(id)
	if err != nil {
		return peerctl.SessionInfo{}, fmt.Errorf("session %s: %w", id, err)
	}
	key, err := peerctl.ProjectKey(c.Project)
	if err != nil {
		return peerctl.SessionInfo{}, fmt.Errorf("session %s project key: %w", id, err)
	}
	by := h.peerPausedBy(id)
	s := peerctl.SessionInfo{
		ID:         id,
		Title:      c.Title,
		CWD:        c.Project,
		Project:    key,
		Kind:       peerctl.KindServe,
		PID:        os.Getpid(),
		Model:      as.model,
		TurnActive: c.TurnActive,
		Paused:     by != "",
		PausedBy:   by,
		PendingAsk: pendingAskSummary(h.livePendingAsks(id)),
	}
	if detail {
		s.Todo = c.Todo
		s.Goal = c.Goal
		s.LastMessage = c.LastMessage
		s.TouchedFiles = as.agent.ChangedFiles()
		s.Browser, s.BrowserNote = h.peerBrowserTabs(c.Project)
		s.CanApprove = as.agent.CanPeerApprove()
	}
	return s, nil
}

// peerBrowserTabs reads the project's embedded-browser strip, keyed the way the
// session's own browser tool keys it: buildAgentSession hands browserToolFor the
// same root (ProjectRoot, or the server's workDir when unset) that c.Project
// carries here. Read-only: no surface content, cookies or form values.
func (h *Handler) peerBrowserTabs(projectRoot string) ([]peerctl.BrowserTab, string) {
	if h.browserTabsStore == nil {
		return nil, peerctl.BrowserUnavailable("browser tab store not available")
	}
	if projectRoot == "" {
		return nil, peerctl.BrowserUnavailable("session has no project root")
	}
	if host := h.projectHostFor(projectRoot); host != "" {
		return nil, peerctl.BrowserUnavailable("project is served by remote host " + host + "; its browser strip lives there")
	}
	return peerctl.StripTabs(h.browserTabsStore.All()[projectRoot])
}

// pendingAskSummary names the asks a session waits on, or "" for none.
func pendingAskSummary(p *PendingAsks) string {
	if p == nil {
		return ""
	}
	var parts []string
	if n := len(p.Permissions); n > 0 {
		parts = append(parts, fmt.Sprintf("%d permission", n))
	}
	if n := len(p.Questions); n > 0 {
		parts = append(parts, fmt.Sprintf("%d question", n))
	}
	return strings.Join(parts, ", ")
}

func (p peerHost) Sessions() ([]peerctl.SessionInfo, error) {
	var out []peerctl.SessionInfo
	for _, id := range p.h.liveSessionIDs() {
		s, err := p.info(id, false)
		if err != nil {
			// The agent was released between listing and reading: not live.
			log.Printf("serve: peer list skips %s: %v", id, err)
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

func (p peerHost) Info(id string) (peerctl.SessionInfo, error) { return p.info(id, true) }

func (p peerHost) Ask(ctx context.Context, id, from, question string) (string, error) {
	as := p.h.lookupAgentSession(id)
	if as == nil || as.agent == nil {
		return "", fmt.Errorf("session %s is not live here", id)
	}
	msgs := p.h.btwMessages(id, as)
	msgs = append(msgs, agent.Message{Role: "user", Content: peerctl.AskMessage(from, question)})
	return as.agent.AskPeer(ctx, msgs)
}

func (p peerHost) Queue(id, from, markedText string) error {
	if err := p.h.enqueueQueuedMessage(id, markedText); err != nil {
		var qe *queueError
		if errors.As(err, &qe) {
			return errors.New(qe.msg)
		}
		return err
	}
	return nil
}

func (p peerHost) Stop(id, from string) error {
	if _, err := p.h.sessions.Resolve(id); err != nil {
		return fmt.Errorf("session %s not found", id)
	}
	p.h.interruptSessionWork(id)
	return nil
}

func (p peerHost) Pause(id, from string) error {
	if !p.h.pausePeerSession(id, from) {
		return fmt.Errorf("session %s not found", id)
	}
	return nil
}

// pausePeerSession pauses a resident session for from and announces it. It
// reports false when the session is not resident here. The peer socket's Pause
// and POST /api/sessions/{id}/peer-pause both go through it.
func (h *Handler) pausePeerSession(id, from string) bool {
	if _, err := h.sessions.Resolve(id); err != nil {
		return false
	}
	h.setPeerPause(id, from)
	h.broadcastEvent(SSEEvent{SessionID: id, Event: "peer_pause", Data: map[string]any{"paused": true, "by": from}})
	return true
}

func (p peerHost) Resume(id, from string) error {
	if !p.h.clearPeerPause(id) {
		return fmt.Errorf("session %s is not paused", id)
	}
	return nil
}

// Browser runs one allowlisted browser action on this session's agent, through
// its own tool path and permission asker (agent.PeerBrowserAction). The tab's
// strip membership, the pending-ask and busy checks were made by
// peerctl.CheckBrowserTarget from Info before this is reached.
func (p peerHost) Browser(ctx context.Context, id string, call peerctl.BrowserCall) (string, error) {
	h := p.h
	as := h.lookupAgentSession(id)
	if as == nil || as.agent == nil {
		return "", fmt.Errorf("session %s is not live here", id)
	}
	c, err := h.sessionCommSnapshot(id)
	if err != nil {
		return "", fmt.Errorf("session %s: %w", id, err)
	}
	// A remote project's browser strip and tool live on that host; this server
	// must not drive a local browser for it.
	if host := h.projectHostFor(c.Project); host != "" {
		return "", errors.New(peerctl.BrowserUnavailable("project is served by remote host " + host + "; its browser runs there"))
	}
	if !as.agent.CanPeerApprove() {
		return "", fmt.Errorf("needs_approval: %s has no interactive approver", id)
	}
	return as.agent.PeerBrowserAction(ctx, call.Peer, call.Action, call.Tab, call.Params)
}
