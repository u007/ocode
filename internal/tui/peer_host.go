package tui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/browsertabs"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/peerctl"
	"github.com/u007/ocode/internal/tool"
)

// peerReplyTimeout bounds how long a peer waits for Update to answer. Update
// only reads or queues here, so a miss means the TUI is wedged.
const peerReplyTimeout = 10 * time.Second

// peerRequestMsg carries one peer control op into Update, which owns all
// model state. Update answers on reply exactly once.
type peerRequestMsg struct {
	op     string
	id     string
	from   string
	text   string
	detail bool
	reply  chan peerReply
}

type peerReply struct {
	info []peerctl.SessionInfo
	err  error
	// ask: the side query runs on the host goroutine, outside Update.
	ag   *agent.Agent
	msgs []agent.Message
}

// tuiPeerHost bridges the peer control socket to the running program.
type tuiPeerHost struct{ p *tea.Program }

// startPeerHost registers the TUI on this process's peer socket. Failure is
// logged, never fatal: the TUI works without it.
func startPeerHost(p *tea.Program) func() {
	unregister, err := peerctl.Register(tuiPeerHost{p: p})
	if err != nil {
		log.Printf("tui: peer control socket unavailable: %v", err)
		return func() {}
	}
	return unregister
}

func (h tuiPeerHost) call(req peerRequestMsg) (peerReply, error) {
	req.reply = make(chan peerReply, 1)
	// Send blocks while Update is busy, so it runs aside; the timeout below
	// then bounds the whole call.
	crashguard.Go(func() { h.p.Send(req) })
	select {
	case r := <-req.reply:
		return r, r.err
	case <-time.After(peerReplyTimeout):
		return peerReply{}, errors.New("tui did not answer the peer request in time")
	}
}

func (h tuiPeerHost) Sessions() ([]peerctl.SessionInfo, error) {
	r, err := h.call(peerRequestMsg{op: peerctl.OpList})
	return r.info, err
}

func (h tuiPeerHost) Info(id string) (peerctl.SessionInfo, error) {
	r, err := h.call(peerRequestMsg{op: peerctl.OpInfo, id: id, detail: true})
	if err != nil {
		return peerctl.SessionInfo{}, err
	}
	// The browser strip is read here, outside Update, so a file read never
	// stalls the TUI's event loop.
	s := r.info[0]
	store, err := peerBrowserStore()
	s.Browser, s.BrowserNote = browserTabsForRoot(store, err, s.CWD)
	return s, nil
}

// peerBrowserStore opens the shared browser-tab store once per process. The file
// is shared by every server process, so this shows the same strip the server
// shows for the same project root.
var peerBrowserStore = sync.OnceValues(browsertabs.NewStore)

// browserTabsForRoot maps the project strip for root. openErr is the error from
// opening the store; a nil store with no error is treated as unavailable too.
func browserTabsForRoot(store *browsertabs.Store, openErr error, root string) ([]peerctl.BrowserTab, string) {
	if openErr != nil {
		return nil, peerctl.BrowserUnavailable(openErr.Error())
	}
	if store == nil {
		return nil, peerctl.BrowserUnavailable("browser tab store not available")
	}
	if root == "" {
		return nil, peerctl.BrowserUnavailable("session project root is not known")
	}
	return peerctl.StripTabs(store.All()[root])
}

func (h tuiPeerHost) Ask(ctx context.Context, id, from, question string) (string, error) {
	r, err := h.call(peerRequestMsg{op: peerctl.OpAsk, id: id, from: from, text: question})
	if err != nil {
		return "", err
	}
	return r.ag.AskPeer(ctx, r.msgs)
}

// Browser runs one browser action for a peer. Update only hands over the agent;
// the action runs on this goroutine, so it never holds the TUI's event loop. The
// agent refuses with browser_unavailable when this TUI session has no browser tool.
func (h tuiPeerHost) Browser(ctx context.Context, id string, call peerctl.BrowserCall) (string, error) {
	r, err := h.call(peerRequestMsg{op: peerctl.OpBrowser, id: id, from: call.Peer})
	if err != nil {
		return "", err
	}
	// A remote project's browser runs on its host, not this machine.
	if host := r.ag.ProjectHost(); host != "" {
		return "", errors.New(peerctl.BrowserUnavailable("project is served by remote host " + host + "; its browser runs there"))
	}
	if !r.ag.CanPeerApprove() {
		return "", fmt.Errorf("needs_approval: %s has no interactive approver", id)
	}
	return r.ag.PeerBrowserAction(ctx, call.Peer, call.Action, call.Tab, call.Params)
}

func (h tuiPeerHost) Queue(id, from, markedText string) error {
	_, err := h.call(peerRequestMsg{op: peerctl.OpQueue, id: id, from: from, text: markedText})
	return err
}

func (h tuiPeerHost) Stop(id, from string) error {
	_, err := h.call(peerRequestMsg{op: peerctl.OpStop, id: id, from: from})
	return err
}

func (h tuiPeerHost) Pause(id, from string) error {
	_, err := h.call(peerRequestMsg{op: peerctl.OpPause, id: id, from: from})
	return err
}

func (h tuiPeerHost) Resume(id, from string) error {
	_, err := h.call(peerRequestMsg{op: peerctl.OpResume, id: id, from: from})
	return err
}

// handlePeerRequest runs one peer op inside Update and answers it.
func (m *model) handlePeerRequest(msg peerRequestMsg) tea.Cmd {
	r, cmd := m.peerOp(msg)
	msg.reply <- r
	return cmd
}

func (m *model) peerOp(msg peerRequestMsg) (peerReply, tea.Cmd) {
	if msg.op == peerctl.OpList {
		if m.sessionID == "" || m.agent == nil {
			return peerReply{}, nil
		}
		s, err := m.peerSessionInfo(false)
		if err != nil {
			return peerReply{err: err}, nil
		}
		return peerReply{info: []peerctl.SessionInfo{s}}, nil
	}
	if m.agent == nil || msg.id != m.sessionID {
		return peerReply{err: fmt.Errorf("session %s is not live in this tui", msg.id)}, nil
	}
	switch msg.op {
	case peerctl.OpInfo:
		s, err := m.peerSessionInfo(true)
		if err != nil {
			return peerReply{err: err}, nil
		}
		return peerReply{info: []peerctl.SessionInfo{s}}, nil
	case peerctl.OpAsk:
		msgs, _ := m.buildAgentMessagesSnapshot()
		msgs = append(msgs, agent.Message{Role: "user", Content: peerctl.AskMessage(msg.from, msg.text)})
		// Tier-1 redaction parity with /btw: mask secrets before the side query.
		if m.redactionRegistry != nil {
			if err := applyTier1UserRedaction(msgs, m.redactionRegistry, m.tier1PIICategories()); err != nil {
				return peerReply{err: fmt.Errorf("redaction failed: %w", err)}, nil
			}
		}
		return peerReply{ag: m.agent, msgs: msgs}, nil
	case peerctl.OpQueue:
		m.peerNotice(msg.from + " queued a message")
		return peerReply{}, m.queuePeerInput(msg.text)
	case peerctl.OpStop:
		m.peerNotice(msg.from + " stopped the turn")
		return peerReply{}, m.interruptActiveWork()
	case peerctl.OpPause:
		m.peerPausedBy = msg.from
		m.peerNotice(msg.from + " paused this session: no queued message, auto-continue or goal resume runs until resume (typing resumes)")
		return peerReply{}, nil
	case peerctl.OpResume:
		if m.peerPausedBy == "" {
			return peerReply{err: fmt.Errorf("session %s is not paused", msg.id)}, nil
		}
		m.peerNotice(msg.from + " resumed this session")
		return peerReply{}, m.resumeFromPeerPause()
	case peerctl.OpBrowser:
		// Only the agent is handed out: the action runs off Update (see Browser).
		return peerReply{ag: m.agent}, nil
	default:
		return peerReply{err: fmt.Errorf("unknown op %q", msg.op)}, nil
	}
}

func (m *model) peerSessionInfo(detail bool) (peerctl.SessionInfo, error) {
	key, err := peerctl.ProjectKey(m.workDir)
	if err != nil {
		return peerctl.SessionInfo{}, fmt.Errorf("project key for %s: %w", m.workDir, err)
	}
	model := ""
	if m.config != nil {
		model = m.config.Model
	}
	s := peerctl.SessionInfo{
		ID:         m.sessionID,
		Title:      m.sessionTitle,
		CWD:        m.workDir,
		Project:    key,
		Kind:       peerctl.KindTUI,
		PID:        os.Getpid(),
		Model:      model,
		TurnActive: m.streaming,
		Paused:     m.peerPausedBy != "",
		PausedBy:   m.peerPausedBy,
	}
	if m.anyAskPending() {
		s.PendingAsk = "permission or question"
	}
	if !detail {
		return s, nil
	}
	if todo := tool.TodoState(); todo != "" {
		s.Todo = todo
	}
	if g, ok := m.agent.Goal(); ok {
		s.Goal = map[string]any{"condition": g.Condition, "status": g.Status, "turns": g.Turns, "last_reason": g.LastReason}
	}
	for i := len(m.messages) - 1; i >= 0; i-- {
		if mm := m.messages[i]; mm.role == roleAssistant && !mm.transient && mm.text != "" {
			s.LastMessage = mm.text
			break
		}
	}
	s.TouchedFiles = m.agent.ChangedFiles()
	s.CanApprove = m.agent.CanPeerApprove()
	return s, nil
}

// peerNotice shows the human which peer drove the session.
func (m *model) peerNotice(text string) {
	m.messages = append(m.messages, message{role: roleAssistant, text: hintStyle.Render("> [peer] " + text), transient: true})
	m.rerenderTranscriptAndMaybeScroll()
}

// resumeFromPeerPause clears the pause and drains anything queued meanwhile.
func (m *model) resumeFromPeerPause() tea.Cmd {
	m.peerPausedBy = ""
	if m.streaming || m.shellInFlight() || m.queueDrainBlocked() {
		return nil
	}
	cmd, _ := m.drainQueuedItems()
	return cmd
}

// submitOrQueueInput sends text as the next user turn, or queues it behind
// whatever runs now: a turn or shell (queued and injected into the live turn),
// or a compaction. It never starts a second turn.
func (m *model) submitOrQueueInput(text string) tea.Cmd {
	if m.streaming || m.shellInFlight() {
		m.queuedItems = append(m.queuedItems, queuedItem{kind: queueItemInput, text: text})
		// Inject only into a live agent turn (see the matching gate in
		// handleChatKeys): during a `!` shell command there is no Step
		// loop, so an injection would never be consumed. shellFinishedMsg
		// drains it instead.
		if m.streaming && m.agent != nil {
			m.agent.EnqueueInjection(agent.Message{Role: "user", Content: text})
		}
		return nil
	}
	if m.compacting || len(m.pendingCompactUIIdx) > 0 {
		m.queuedItems = append(m.queuedItems, queuedItem{kind: queueItemCompactInput, text: text})
		return nil
	}
	return m.processFileReferences(text)
}

// queuePeerInput is submitOrQueueInput for a peer: on an idle session it also
// holds the text while a pause or a pending ask blocks the queue.
func (m *model) queuePeerInput(text string) tea.Cmd {
	if !m.streaming && !m.shellInFlight() && m.queueDrainBlocked() {
		m.queuedItems = append(m.queuedItems, queuedItem{kind: queueItemInput, text: text})
		m.layout()
		return nil
	}
	return m.submitOrQueueInput(text)
}
