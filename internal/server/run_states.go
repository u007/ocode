package server

import (
	"errors"
	"sort"
	"strings"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/tool"
)

// ErrPermissionPending is returned by runTurn when a session's transcript
// tail is still an unresolved PERMISSION_ASK: the turn is refused outright
// (no message appended, no Step call) rather than stepping the agent on top
// of a decision the user hasn't made yet. Every turn entry point (HandleChat,
// HandleSendMessage, the async turn-job queue) funnels through runTurn, so
// this is the single choke point that stops a second request — another
// browser tab, the desktop shell, a scheduler/Telegram dispatch — from
// resuming the agent loop while a permission dialog is still up.
var ErrPermissionPending = errors.New("a permission decision is pending for this session; resolve it before sending a new message")

// ErrTurnCancelled marks a turn that the USER stopped (Stop button / Esc),
// as opposed to one that failed. The distinction matters to the web/desktop
// client: a cancellation is an expected outcome of the user's own action, so
// it must NOT paint a red error banner or offer the "Retry the last message"
// affordance. A genuine failure (provider 500, network error) still does.
//
// It is a sentinel rather than a bare string so publishTurnError can mark the
// event frame without string-matching on the error text, and so the client
// receives an explicit "cancelled": true flag instead of having to guess.
var ErrTurnCancelled = errors.New("cancelled")

// IsTurnCancelled reports whether err is (or wraps) the user-cancellation
// sentinel. The server wraps it with context in some paths, so errors.Is is
// used rather than a string comparison.
func IsTurnCancelled(err error) bool {
	return errors.Is(err, ErrTurnCancelled)
}

// RunState is a minimal cross-package view of one top-level agent run.
// The desktop shell polls this for dock-badge counts and finished-run
// notifications; it deliberately excludes transcripts (see agentRunDTO for
// the full web-facing shape).
type RunState struct {
	SessionID string // "" for the /rc-bridged TUI agent
	ID        string
	Name      string
	Ended     bool
	Failed    bool
}

// RunStates returns one entry per top-level run across the /rc agent (if
// any) and every per-session server agent, in registry (chronological)
// order per agent. Session keys iterate sorted so output is stable.
// Unpaginated: bounded small set (active agents only).
//
// Reading run.Status without the run's own mutex matches buildRunDTO's
// existing access pattern (the locked accessor is unexported in package
// agent).
func (h *Handler) RunStates() []RunState {
	h.mu.Lock()
	rc := h.rc
	sessionIDs := make([]string, 0, len(h.agents))
	agents := make(map[string]*agent.Agent, len(h.agents))
	for id, as := range h.agents {
		sessionIDs = append(sessionIDs, id)
		agents[id] = as.agent
	}
	h.mu.Unlock()

	sort.Strings(sessionIDs)

	out := []RunState{}
	appendRuns := func(sessionID string, ag *agent.Agent) {
		if ag == nil || ag.Runs() == nil {
			return
		}
		for _, r := range ag.Runs().Snapshot() {
			status := r.CurrentStatus()
			out = append(out, RunState{
				SessionID: sessionID,
				ID:        r.ID,
				Name:      r.Name,
				Ended:     status.IsTerminal(),
				Failed:    status == agent.RunFailed,
			})
		}
	}

	if rc != nil {
		appendRuns("", rc.Agent())
	}
	for _, id := range sessionIDs {
		appendRuns(id, agents[id])
	}
	return out
}

// RunStates exposes the handler snapshot at the Server level for in-process
// consumers (the desktop shell).
func (s *Server) RunStates() []RunState {
	return s.handler.RunStates()
}

// PendingPermissionAsks counts sessions currently blocked on a prompt the user
// has not answered, from EVERY source, for the same reason livePendingAsks
// merges them:
//
//   - Main-agent asks: the agent pauses a turn after emitting a PERMISSION_ASK:
//     tool message (see Agent.Step's pauseAfterResults), so the session is
//     pending exactly when its trailing tool-call round still contains one.
//   - Sub-agent asks: a child parked in as.childAsks, which has its own mutex
//     and never takes as.mu. This source is read unconditionally — a session
//     parked on a sub-agent ask is mid-turn BY CONSTRUCTION (the parent's turn
//     holds as.mu for the whole dispatch), so the TryLock skip below would
//     under-count exactly the sessions this badge exists to flag.
//   - Parked Claude Code questions: a question parked in as.childQuestions by
//     the AskUserQuestion bridge. Same registry shape and same reasoning as
//     childAsks: it never reaches the transcript, it is raised from inside the
//     turn, and it is readable while the turn holds as.mu — so it is read
//     unconditionally too.
//
// Each session's messages are read under its own as.mu (not h.mu): a running
// turn mutates as.messages concurrently, so a snapshot taken under h.mu alone
// would race — see findPendingSession's comment for the same hazard.
//
// The transcript read is a non-blocking TryLock: runTurn holds as.mu for the
// whole turn, and this is polled by the desktop badge watcher and the quit
// dialog, so a blocking Lock parks the caller until that turn ends. For the
// SENTINEL source a failed TryLock does mean "not pending" (the turn returns
// before the pause) — but only for that source, which is why the registries
// are consulted outside the lock.
func (h *Handler) PendingPermissionAsks() int {
	h.mu.Lock()
	sessions := make([]*agentSession, 0, len(h.agents))
	for _, as := range h.agents {
		sessions = append(sessions, as)
	}
	h.mu.Unlock()

	count := 0
	for _, as := range sessions {
		if len(as.childAsks.list()) > 0 || len(as.childQuestions.list()) > 0 {
			count++
			continue
		}
		if !as.mu.TryLock() {
			continue
		}
		pending := tailIsPermissionAsk(as.messages)
		as.mu.Unlock()
		if pending {
			count++
		}
	}
	return count
}

// trailingToolRunStart returns the index of the first message in the run of
// consecutive tool-role messages at the end of msgs — the results of the
// most recent assistant tool-call round. A single round can pause on more
// than one unresolved ask when the model dispatches several tool calls that
// each require a decision (parallel/group dispatch runs them concurrently
// before any pause check), so callers must search this whole run instead of
// assuming the literal last message is the only — or the right — one.
func trailingToolRunStart(msgs []agent.Message) int {
	i := len(msgs)
	for i > 0 && msgs[i-1].Role == "tool" {
		i--
	}
	return i
}

// tailIsPermissionAsk reports whether the most recent tool-call round still
// has an unresolved permission ask anywhere in it (not just as the literal
// last message — see trailingToolRunStart). A resolved ask has its sentinel
// content replaced in place, so once every ask in the round is answered this
// returns false again.
func tailIsPermissionAsk(msgs []agent.Message) bool {
	for i := trailingToolRunStart(msgs); i < len(msgs); i++ {
		if strings.HasPrefix(msgs[i].Content, tool.SentinelPermissionAsk) {
			return true
		}
	}
	return false
}

// PendingPermissionAsks exposes the pending-prompt count at the Server level
// for in-process consumers (the desktop shell badge).
func (s *Server) PendingPermissionAsks() int {
	return s.handler.PendingPermissionAsks()
}
