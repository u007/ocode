// Package peerctl is the local control plane that lets another agent process
// (Claude Code, or a second ocode) find the ocode sessions live on this
// machine and drive them: read state, ask a side question, queue a message as
// an external agent, stop, pause and resume.
//
// Every ocode process that hosts sessions (TUI, serve, desktop) listens on one
// Unix socket, <GlobalDataDir>/peers/<pid>.sock. The directory is 0700, so the
// only clients are processes of the same user; there is no token. A socket
// that accepts a connection is live; a reader removes one that refuses.
//
// Wire format: the client writes one JSON Request line, the server answers
// with one JSON Response line and closes the connection.
package peerctl

import (
	"fmt"
	"regexp"
	"time"
)

// Ops a Request may carry.
const (
	OpList   = "list"
	OpInfo   = "info"
	OpAsk    = "ask"
	OpQueue  = "queue"
	OpStop   = "stop"
	OpPause  = "pause"
	OpResume = "resume"
	OpWait   = "wait"
	// OpBrowser runs one allowlisted browser action on a tab of the session's
	// project strip, through the target's own permission path. See browser_action.go.
	OpBrowser = "browser"
)

// Host kinds reported in SessionInfo.Kind.
const (
	KindTUI   = "tui"
	KindServe = "serve"
)

const (
	// DefaultTimeout bounds ask and wait when the request sets none.
	DefaultTimeout = 180 * time.Second
	// MaxTimeout caps any requested timeout.
	MaxTimeout = 30 * time.Minute
)

// Request is one client call.
type Request struct {
	Op         string `json:"op"`
	SessionID  string `json:"session_id,omitempty"`
	From       string `json:"from,omitempty"`
	Content    string `json:"content,omitempty"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
	// Tab, Action and Args carry an OpBrowser call: the strip tab id, the
	// peer-facing action name and its key=value arguments.
	Tab    string            `json:"tab,omitempty"`
	Action string            `json:"action,omitempty"`
	Args   map[string]string `json:"args,omitempty"`
}

// Response is the single reply to a Request. Error is set on failure.
type Response struct {
	Error    string        `json:"error,omitempty"`
	Sessions []SessionInfo `json:"sessions,omitempty"`
	Session  *SessionInfo  `json:"session,omitempty"`
	Answer   string        `json:"answer,omitempty"`
	// Result is the text a browser action returned (OpBrowser only).
	Result string `json:"result,omitempty"`
}

// SessionInfo describes one live session. List fills the identity and state
// fields; Info also fills the detail fields (todo and below).
type SessionInfo struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	CWD   string `json:"cwd"`
	// Project is the session's ProjectKey: equal for a checkout and all its
	// linked worktrees.
	Project    string `json:"project"`
	Kind       string `json:"kind"`
	PID        int    `json:"pid"`
	Model      string `json:"model,omitempty"`
	TurnActive bool   `json:"turn_active"`
	Paused     bool   `json:"paused"`
	PausedBy   string `json:"paused_by,omitempty"`
	// PendingAsk names a permission or question the session waits on. Only
	// the human answers it; peers can only see it.
	PendingAsk string `json:"pending_ask,omitempty"`

	// Todo and Goal are the host's own JSON shapes, passed through.
	Todo         any      `json:"todo,omitempty"`
	Goal         any      `json:"goal,omitempty"`
	LastMessage  string   `json:"last_message,omitempty"`
	TouchedFiles []string `json:"touched_files,omitempty"`

	// Browser is the embedded-browser tab strip of the session's project (Info
	// only, read-only). BrowserNote says why Browser could not be read, or that
	// the strip has no tabs, so an empty Browser is never ambiguous.
	Browser     []BrowserTab `json:"browser,omitempty"`
	BrowserNote string       `json:"browser_note,omitempty"`
	// CanApprove reports that the session has a blocking permission asker, so a
	// browser action's own permission prompt can reach a human. Info only; absent
	// means false, which refuses a browser call.
	CanApprove bool `json:"can_approve,omitempty"`
}

// BrowserTab is one tab of a project's embedded browser: its id, strip title,
// current URL and whether it is the active tab. It carries no page content,
// cookies or form values.
type BrowserTab struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Active bool   `json:"active"`
}

var fromPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

// ValidateFrom checks a requester name. It ends up inside the transcript
// marker, so it must not carry brackets, spaces or newlines.
func ValidateFrom(from string) error {
	if !fromPattern.MatchString(from) {
		return fmt.Errorf("invalid from %q: use 1-40 of A-Z a-z 0-9 . _ -", from)
	}
	return nil
}

// ExternalMessage marks text as sent by an external agent. The marker is a
// first line deliberately unlike "[ocode:", so the session treats the message
// as a user turn (hooks, auto-continue) while the transcript shows its source.
func ExternalMessage(from, text string) string {
	return "[external-agent:" + from + "]\n" + text
}

// AskMessage frames a peer's side question as the last user message of the
// side query. The answer goes back to the peer only; nothing is persisted.
func AskMessage(from, question string) string {
	return "[external-agent:" + from + " asks]\n" + question +
		"\n\nAnswer from this session's context and the repository. Read-only: change nothing."
}
